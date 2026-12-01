package main

import (
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/asuka/internal/progress"
	"github.com/egoist/asuka/lang/bytecode"
	"github.com/egoist/asuka/lang/target"
)

// buildIOS makes a release build: an .ipa signed for distribution, or
// with --simulator a release .app for the simulator. No Xcode project:
// swiftc compiles the host (optimized), the core is built for the
// device, actool compiles the icon, and the bundle is signed with the
// provisioning profile that fits.
func buildIOS(app *asukaApp, o *buildOptions) error {
	start := time.Now()
	cfg := app.cfg
	sdkName := "iphoneos"
	if o.simulator {
		sdkName = "iphonesimulator"
	}
	// tvOS: the same, with its SDK (tv.go), without the extensions it
	// has none of.
	if o.platform == platformTVOS {
		sdkName = map[bool]string{true: "appletvsimulator", false: "appletvos"}[o.simulator]
		cfg.dropTVExtensions()
	}
	// The watch app the iPhone app carries ([watch] companion), built from
	// the config as asuka.toml has it, before the iPhone build adds its
	// packages' needs.
	var watchApp *asukaApp
	if cfg.Watch.Companion && o.platform != platformTVOS && o.dev == nil {
		w := *app
		w.cfg = cfg.clone()
		watchApp = &w
	}
	tc, err := newIOSToolchainFor(sdkName, o.verbose)
	if err != nil {
		return err
	}
	tc.release = o.dev == nil
	work, err := workDir(app, "ios-release-"+sdkName)
	if o.dev != nil {
		// asuka dev on a device: a debug build, signed for it.
		work, err = workDir(app, "ios-device")
	}
	if err != nil {
		return err
	}
	// Sign first: no point building for a profile that isn't there. The
	// share extension has a bundle ID, and so a profile, of its own (a
	// wildcard one can serve both), from the app's team.
	var prof, shareProf, widgetProf, notificationProf, watchProf *profile
	if !o.simulator {
		want := o.profile
		if want == "" {
			want = cfg.IOS.Profile
		}
		if prof, err = o.pickProfile(cfg.IOS.Team, cfg.ID, want); err != nil {
			return err
		}
		fmt.Fprintf(progress.Stdout, "asuka: signing with %q (%s, team %s) as %s\n", prof.name, prof.kind, prof.team, prof.identityName)
		if cfg.ShareTarget.on {
			if shareProf, err = o.pickProfile(prof.team, cfg.shareID(), cfg.IOS.ShareProfile); err != nil {
				return fmt.Errorf("the share extension (asuka.toml's shareTarget): %v", err)
			}
			fmt.Fprintf(progress.Stdout, "asuka: signing the share extension with %q\n", shareProf.name)
		}
		if len(cfg.iosWidgets()) > 0 {
			if widgetProf, err = o.pickProfile(prof.team, cfg.widgetID(), cfg.IOS.WidgetProfile); err != nil {
				return fmt.Errorf("the widget extension (asuka.toml's widgets): %v", err)
			}
			fmt.Fprintf(progress.Stdout, "asuka: signing the widget extension with %q\n", widgetProf.name)
		}
		if watchApp != nil {
			if watchProf, err = pickWatchProfile(cfg, prof.team, cfg.Watch.Profile, o.distribution); err != nil {
				return err
			}
		}
	}
	fmt.Fprintf(progress.Stdout, "asuka: building %s %s (%d) for %s\n", cfg.Name, cfg.Version, cfg.Build, map[bool]string{true: "the simulator", false: "devices"}[o.simulator])
	if tc.tv() {
		fmt.Fprintln(progress.Stdout, "asuka: (tvOS: an Apple TV app)")
	}
	if err := generateNatives(app); err != nil {
		return err
	}
	// The core: with the app compiled in, or, for asuka dev on a device,
	// the player's, which loads the app's bytecode, with every feature.
	var m *bytecode.Module
	features := []string(nil)
	if o.dev == nil {
		if m, err = app.compile(target.IOS); err != nil {
			return err
		}
		features = usedFeatures(app, cfg)
		// tvOS's updates are its own: another fingerprint, another feed.
		if tc.updates, err = app.otaUpdates(map[bool]string{true: platformTVOS, false: platformIOS}[tc.tv()], m); err != nil {
			return err
		}
	} else {
		features = playerFeatures(app, cfg)
		// It reaches asuka dev on the local network.
		if cfg.IOS.Usage == nil {
			cfg.IOS.Usage = map[string]string{}
		}
		if cfg.IOS.Usage["NSLocalNetworkUsageDescription"] == "" {
			cfg.IOS.Usage["NSLocalNetworkUsageDescription"] = "To reach asuka dev on your computer, which runs the app you're working on."
		}
	}
	lib, err := tc.buildCore(work, m, app.c)
	if err != nil {
		return err
	}
	hostObj, err := tc.buildHost(work, app, features)
	if err != nil {
		return err
	}
	if tc.tv() {
		cfg.dropTVExtensions() // what the features asked for
	}
	// The widget extension of an app with Live Activities and no widgets,
	// likewise known once its features are.
	if cfg.widgetExtension() && widgetProf == nil && !o.simulator {
		if widgetProf, err = o.pickProfile(prof.team, cfg.widgetID(), cfg.IOS.WidgetProfile); err != nil {
			return fmt.Errorf("the widget extension (platform/liveactivity's Live Activities): %v", err)
		}
		fmt.Fprintf(progress.Stdout, "asuka: signing the widget extension with %q\n", widgetProf.name)
	}
	// The Notification Service Extension (platform/push's rewrite), whose profile is
	// known once the features are: signed with one of its own, likewise.
	if cfg.pushRewrite && !o.simulator {
		if notificationProf, err = o.pickProfile(prof.team, cfg.notificationID(), cfg.IOS.NotificationProfile); err != nil {
			return fmt.Errorf("the Notification Service Extension (platform/push's rewrite): %v", err)
		}
		fmt.Fprintf(progress.Stdout, "asuka: signing the Notification Service Extension with %q\n", notificationProf.name)
	}
	bundle := filepath.Join(work, safeName(cfg.Name)+".app")
	os.RemoveAll(bundle)
	if err := os.MkdirAll(bundle, 0o755); err != nil {
		return err
	}
	var ents []string
	if o.simulator {
		if ents, err = simulatorEntitlements(work, cfg); err != nil {
			return err
		}
	}
	code, err := tc.linkApp(work, bundle, cfg, hostObj, lib, ents)
	if err != nil {
		return err
	}
	if err := tc.embedPackages(bundle); err != nil {
		return err
	}
	os.RemoveAll(filepath.Join(work, "dSYMs"))
	if cfg.sharedLayout() && o.dev == nil {
		if err := tc.dsym(work, code, fwName+".framework"); err != nil {
			return err
		}
	}
	if o.dev == nil {
		if err := tc.dsym(work, filepath.Join(bundle, appExe), filepath.Base(bundle)); err != nil {
			return err
		}
	}
	if err := copyDir(filepath.Join(app.dir, "assets"), filepath.Join(bundle, "assets")); err != nil {
		return err
	}
	if err := cfg.copyGoogleServices(bundle, cfg.ID); err != nil {
		return err
	}
	// The privacy manifest, which App Store Connect requires.
	manifest, err := privacyManifest(app.dir, code, cfg.IOS.Collected...)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(bundle, "PrivacyInfo.xcprivacy"), manifest, 0o644); err != nil {
		return err
	}
	info, err := tc.infoPlist(cfg, o.simulator)
	if err != nil {
		return err
	}
	cfg.plistLocalizations(info)
	if err := cfg.writeLprojs(bundle); err != nil {
		return err
	}
	infoPath := filepath.Join(bundle, "Info.plist")
	if err := os.WriteFile(infoPath, []byte(plist(info)), 0o644); err != nil {
		return err
	}
	icon := cfg.Icon != "" || tc.tv() && cfg.TV.Banner != ""
	if !icon && o.dev == nil {
		fmt.Fprintln(progress.Stdout, "asuka: no icon in asuka.toml; the App Store needs one (1024×1024 PNG)")
	}
	if icon || cfg.splashOn() {
		if err := tc.compileAssets(cfg, work, bundle, infoPath, icon); err != nil {
			return err
		}
	}
	// The share extension, signed before the app, whose signature seals it.
	if cfg.ShareTarget.on {
		exe, err := tc.buildShare(work, cfg, code)
		if err != nil {
			return err
		}
		appex, err := embedShare(bundle, exe, cfg.shareInfo(info))
		if err != nil {
			return err
		}
		if err := tc.keepSymbols(work, exe, filepath.Base(appex)); err != nil {
			return err
		}
		if o.simulator {
			err = tc.run(work, nil, "codesign", "--force", "--sign", simulatorIdentity(cfg.IOS.Team), appex)
		} else {
			err = shareProf.sign(tc, work, appex, cfg.shareID(), nil, cfg.appGroup(), cfg.keychainGroup(prof.team), nil)
		}
		if err != nil {
			return err
		}
	}
	// The Notification Service Extension, likewise.
	if cfg.pushRewrite {
		exe, err := tc.buildNotification(work, cfg, code)
		if err != nil {
			return err
		}
		appex, err := embedNotification(bundle, exe, cfg.notificationInfo(info))
		if err != nil {
			return err
		}
		if o.simulator {
			err = tc.run(work, nil, "codesign", "--force", "--sign", simulatorIdentity(cfg.IOS.Team), appex)
		} else {
			err = notificationProf.sign(tc, work, appex, cfg.notificationID(), nil, cfg.appGroup(), cfg.keychainGroup(prof.team), nil)
		}
		if err != nil {
			return err
		}
	}
	// The widget extension (widgets, Live Activities), likewise.
	if cfg.widgetExtension() {
		exe, err := tc.buildWidgets(work, cfg)
		if err != nil {
			return err
		}
		appex, err := embedWidgets(bundle, exe, cfg.widgetInfo(info))
		if err != nil {
			return err
		}
		if err := tc.keepSymbols(work, exe, filepath.Base(appex)); err != nil {
			return err
		}
		if err := cfg.writeLprojs(appex); err != nil {
			return err
		}
		if o.simulator {
			err = tc.run(work, nil, "codesign", "--force", "--sign", simulatorIdentity(cfg.IOS.Team), appex)
		} else {
			err = widgetProf.sign(tc, work, appex, cfg.widgetID(), nil, cfg.appGroup(), "", nil)
		}
		if err != nil {
			return err
		}
	}
	// The watch app, signed before the app, whose signature seals it.
	if watchApp != nil {
		if err := embedCompanionWatch(watchApp, o.simulator, watchProf, o.verbose, work, bundle); err != nil {
			return err
		}
	}
	identity := simulatorIdentity(cfg.IOS.Team)
	if !o.simulator {
		identity = prof.identity
	} else if identity == "-" && len(cfg.Shortcuts) > 0 {
		fmt.Fprintln(progress.Stdout, "asuka: no Apple Development identity in the keychain: the app is signed ad hoc, and its shortcuts' App Intents won't run (Xcode › Settings › Accounts makes one)")
	}
	if err := tc.signFrameworks(work, bundle, identity); err != nil {
		return err
	}
	if o.simulator {
		if err := tc.run(work, nil, "codesign", "--force", "--sign", identity, bundle); err != nil {
			return err
		}
		out := filepath.Join(o.out, filepath.Base(bundle))
		os.RemoveAll(out)
		if err := tc.run(work, nil, "ditto", bundle, out); err != nil {
			return err
		}
		if dsyms, err := tc.writeSymbols(work, o.out, safeName(cfg.Name)); err != nil {
			return err
		} else if dsyms != "" {
			fmt.Fprintln(progress.Stdout, "asuka:", dsyms, "(its symbols, for crash reports)")
		}
		fmt.Fprintf(progress.Stdout, "asuka: %s in %.0fs (install: xcrun simctl install booted %s)\n", out, time.Since(start).Seconds(), out)
		return nil
	}
	if err := prof.sign(tc, work, bundle, cfg.ID, cfg.associatedDomains(false), cfg.appGroup(), cfg.keychainGroup(prof.team), cfg); err != nil {
		return err
	}
	if o.dev != nil {
		o.dev.bundle = bundle
		return nil
	}
	ipa := ipaPath(cfg, o)
	if err := packIPA(tc, work, bundle, ipa); err != nil {
		return err
	}
	dsyms, err := tc.writeSymbols(work, o.out, safeName(cfg.Name))
	if err != nil {
		return err
	}
	if dsyms != "" {
		fmt.Fprintln(progress.Stdout, "asuka:", dsyms, "(its symbols: upload them to your crash service; the .ipa has them for App Store Connect)")
	}
	fmt.Fprintf(progress.Stdout, "asuka: %s in %.0fs\n", ipa, time.Since(start).Seconds())
	if prof.kind == "app-store" {
		p := map[bool]string{true: platformTVOS, false: platformIOS}[tc.tv()]
		fmt.Fprintf(progress.Stdout, "asuka: asuka publish --target %s builds and uploads it to App Store Connect (or upload this one: asuka publish --target %s --file %s)\n", p, p, ipa)
	}
	return nil
}

func safeName(s string) string {
	s = regexp.MustCompile(`[/\\:*?"<>|]+`).ReplaceAllString(s, "-")
	if s == "" {
		return "App"
	}
	return s
}

func newIOSToolchainFor(sdkName string, verbose bool) (*iosToolchain, error) {
	return newAppleToolchain(sdkName, verbose)
}

// infoPlist is a release build's Info.plist, with the build keys App
// Store validation checks.
func (t *iosToolchain) infoPlist(cfg *appConfig, simulator bool) (map[string]any, error) {
	sdkVersion, err := output("xcrun", "--sdk", t.sdkName, "--show-sdk-version")
	if err != nil {
		return nil, err
	}
	sdkBuild, _ := output("xcrun", "--sdk", t.sdkName, "--show-sdk-build-version")
	xcode, xcodeBuild := xcodeVersion()
	platform := t.bundlePlatform()
	var orient []string
	if cfg.allows("portrait") {
		orient = append(orient, "UIInterfaceOrientationPortrait")
	}
	if cfg.allows("landscape") {
		orient = append(orient, "UIInterfaceOrientationLandscapeLeft", "UIInterfaceOrientationLandscapeRight")
	}
	m := map[string]any{
		"CFBundleIdentifier":                   cfg.ID,
		"CFBundleExecutable":                   "AsukaApp",
		"CFBundleName":                         cfg.Name,
		"CFBundleDisplayName":                  cfg.Name,
		"CFBundlePackageType":                  "APPL",
		"CFBundleShortVersionString":           cfg.Version,
		"CFBundleVersion":                      strconv.Itoa(cfg.Build),
		"CFBundleInfoDictionaryVersion":        "6.0",
		"CFBundleDevelopmentRegion":            "en",
		"CFBundleSupportedPlatforms":           []string{platform},
		"MinimumOSVersion":                     iosMin,
		"LSRequiresIPhoneOS":                   true,
		"UIDeviceFamily":                       cfg.iosDevices(),
		"UIRequiredDeviceCapabilities":         []string{"arm64"},
		"UILaunchScreen":                       map[string]any{},
		"CADisableMinimumFrameDurationOnPhone": true, // 120 Hz on ProMotion iPhones
		"UIApplicationSceneManifest":           cfg.sceneManifest(),
		"UISupportedInterfaceOrientations":     orient,
		"DTPlatformName":                       t.sdkName,
		"DTPlatformVersion":                    sdkVersion,
		"DTSDKName":                            t.sdkName + sdkVersion,
		"DTSDKBuild":                           sdkBuild,
		"DTPlatformBuild":                      sdkBuild,
		"DTXcode":                              xcode,
		"DTXcodeBuild":                         xcodeBuild,
		"DTCompiler":                           "com.apple.compilers.llvm.clang.1_0",
	}
	switch cfg.IOS.NonExemptEncryption {
	case "yes":
		m["ITSAppUsesNonExemptEncryption"] = true
	case "ask":
		// Said nothing: App Store Connect asks at each upload.
	default:
		m["ITSAppUsesNonExemptEncryption"] = false
	}
	if o := cfg.ipadOrientations(); o != nil {
		m["UISupportedInterfaceOrientations~ipad"] = o
	}
	if t.tv() {
		t.tvInfo(m)
	}
	if t := cfg.urlTypes(true); t != nil {
		m["CFBundleURLTypes"] = t
	}
	for k, v := range cfg.IOS.Usage {
		m[k] = v
	}
	for _, k := range cfg.iosTrue {
		m[k] = true
	}
	for k, v := range cfg.plistExtras() {
		m[k] = v
	}
	if g := cfg.appGroup(); g != "" {
		m["AsukaAppGroup"] = g
	}
	if cfg.ShareTarget.on && cfg.shareSheet {
		m["AsukaShareSheet"] = true
	}
	if cfg.pushRewrite {
		m["AsukaNotificationService"] = true
	}
	for k, v := range cfg.IOS.InfoPlist {
		m[k] = v
	}
	return m, nil
}

// xcodeVersion returns DTXcode (16.2 → "1620") and the build.
func xcodeVersion() (string, string) {
	out, err := output("xcodebuild", "-version")
	if err != nil {
		return "", ""
	}
	var ver, build string
	for _, l := range strings.Split(out, "\n") {
		if v, ok := strings.CutPrefix(l, "Xcode "); ok {
			ver = v
		}
		if b, ok := strings.CutPrefix(l, "Build version "); ok {
			build = b
		}
	}
	p := strings.Split(ver, ".")
	for len(p) < 3 {
		p = append(p, "0")
	}
	major, _ := strconv.Atoi(p[0])
	return fmt.Sprintf("%02d%s%s", major, p[1][:1], p[2][:1]), build
}

// compileAssets compiles the asset catalog (writeAssetCatalog: the app
// icon from asuka.toml's icon, if icon, and the splash's image and color)
// into the bundle, merging the icon keys into Info.plist.
func (t *iosToolchain) compileAssets(cfg *appConfig, work, bundle, infoPath string, icon bool) error {
	cat, err := writeAssetCatalog(cfg, work, icon && !t.tv())
	if err != nil {
		return err
	}
	partial := filepath.Join(work, "assets-info.plist")
	args := []string{"actool", "--compile", bundle, "--platform", t.sdkName,
		"--minimum-deployment-target", t.minOS()}
	if t.tv() {
		// Apple TV's icon (a layered image, made of the icon or tv.banner)
		// and top shelf images.
		args = append(args, "--target-device", "tv")
		if icon {
			if err := cfg.writeTVBrandAssets(cat); err != nil {
				return err
			}
			args = append(args, "--app-icon", tvBrandAssets)
			for _, name := range cfg.alternateIconNames() {
				args = append(args, "--alternate-app-icon", name)
			}
		}
	} else {
		args = append(args, "--target-device", "iphone")
	}
	if icon && !t.tv() {
		args = append(args, "--app-icon", "AppIcon")
		// Info.plist's CFBundleAlternateIcons, which setAlternateIconName
		// picks from.
		for _, name := range cfg.alternateIconNames() {
			args = append(args, "--alternate-app-icon", name)
		}
	}
	if !t.tv() && slices.Contains(cfg.iosDevices(), 2) {
		args = append(args, "--target-device", "ipad") // the iPad's icon sizes, CFBundleIcons~ipad
	}
	args = append(args, "--output-partial-info-plist", partial, "--output-format", "human-readable-text", cat)
	if err := t.run(work, nil, "xcrun", args...); err != nil {
		return err
	}
	return t.run(work, nil, "/usr/libexec/PlistBuddy", "-c", "Merge "+partial, infoPath)
}

func packIPA(t *iosToolchain, work, bundle, ipa string) error {
	stage := filepath.Join(work, "ipa")
	os.RemoveAll(stage)
	payload := filepath.Join(stage, "Payload")
	if err := os.MkdirAll(payload, 0o755); err != nil {
		return err
	}
	if err := t.run(work, nil, "ditto", bundle, filepath.Join(payload, filepath.Base(bundle))); err != nil {
		return err
	}
	if err := t.ipaSymbols(work, stage); err != nil {
		return err
	}
	os.Remove(ipa)
	if err := t.run(stage, nil, "ditto", "-c", "-k", "--sequesterRsrc", "--keepParent", "Payload", ipa); err != nil {
		return err
	}
	if !exists(filepath.Join(stage, "Symbols")) {
		return nil
	}
	// Beside Payload, at the archive's root.
	return t.run(stage, nil, "zip", "-qry", ipa, "Symbols")
}

// Provisioning profiles

type profile struct {
	path, name, uuid, team, appID string
	kind                          string // app-store, ad-hoc, development, enterprise
	expires                       time.Time
	certs                         []string // SHA-1s of the certificates it allows
	devices                       []string // the UDIDs a development or ad hoc one installs on
	identity                      string   // the SHA-1 of the keychain identity that signs with it
	identityName                  string
	platforms                     []string // what it's for: iOS, tvOS, visionOS...
}

// forPlatform reports whether the profile signs apps for platform (iOS,
// tvOS): a profile that doesn't say is iOS's.
func (p *profile) forPlatform(platform string) bool {
	if len(p.platforms) == 0 {
		return platform == "iOS"
	}
	return slices.Contains(p.platforms, platform)
}

func profileDirs() []string {
	home, _ := os.UserHomeDir()
	return []string{
		filepath.Join(home, "Library", "Developer", "Xcode", "UserData", "Provisioning Profiles"),
		filepath.Join(home, "Library", "MobileDevice", "Provisioning Profiles"),
	}
}

// readProfile decodes a .mobileprovision (a signed plist).
func readProfile(path string) (*profile, error) {
	raw, err := exec.Command("security", "cms", "-D", "-i", path).Output()
	if err != nil {
		return nil, fmt.Errorf("%s: can't decode", path)
	}
	tmp, err := os.CreateTemp("", "asuka-profile-*.plist")
	if err != nil {
		return nil, err
	}
	defer os.Remove(tmp.Name())
	tmp.Write(raw)
	tmp.Close()
	get := func(key string) string {
		out, _ := exec.Command("plutil", "-extract", key, "raw", "-o", "-", tmp.Name()).Output()
		return strings.TrimSpace(string(out))
	}
	p := &profile{path: path, name: get("Name"), uuid: get("UUID"), team: get("TeamIdentifier.0"), appID: get("Entitlements.application-identifier")}
	if js, err := exec.Command("plutil", "-extract", "Platform", "json", "-o", "-", tmp.Name()).Output(); err == nil {
		json.Unmarshal(js, &p.platforms)
	}
	p.expires, _ = time.Parse(time.RFC3339, get("ExpirationDate"))
	switch {
	case get("ProvisionsAllDevices") == "true":
		p.kind = "enterprise"
	case get("Entitlements.get-task-allow") == "true":
		p.kind = "development"
	case get("ProvisionedDevices") != "":
		p.kind = "ad-hoc"
	default:
		p.kind = "app-store"
	}
	if js, err := exec.Command("plutil", "-extract", "ProvisionedDevices", "json", "-o", "-", tmp.Name()).Output(); err == nil {
		json.Unmarshal(js, &p.devices)
	}
	n, _ := strconv.Atoi(get("DeveloperCertificates"))
	for i := 0; i < n; i++ {
		der, err := base64.StdEncoding.DecodeString(get(fmt.Sprintf("DeveloperCertificates.%d", i)))
		if err == nil {
			sum := sha1.Sum(der)
			p.certs = append(p.certs, strings.ToUpper(hex.EncodeToString(sum[:])))
		}
	}
	return p, nil
}

// identities are the keychain's code signing identities, by SHA-1.
func identities() map[string]string {
	out, _ := exec.Command("security", "find-identity", "-v", "-p", "codesigning").Output()
	m := map[string]string{}
	re := regexp.MustCompile(`\d+\) ([0-9A-F]{40}) "(.+)"`)
	for _, l := range strings.Split(string(out), "\n") {
		if s := re.FindStringSubmatch(l); s != nil {
			m[s[1]] = s[2]
		}
	}
	return m
}

// matches reports how well appID (TEAM.id or TEAM.prefix.*) fits id:
// 0 not at all, more for a closer fit.
func (p *profile) matches(team, id string) int {
	pt, pid, ok := strings.Cut(p.appID, ".")
	if !ok || (team != "" && pt != team) {
		return 0
	}
	if pid == id {
		return 1000
	}
	if prefix, ok := strings.CutSuffix(pid, "*"); ok && strings.HasPrefix(id, prefix) {
		return 1 + len(prefix)
	}
	return 0
}

// pickProfile finds the provisioning profile to sign the bundle ID id
// with: want (a path, name or UUID) if given, else the closest unexpired
// match for id, the team (if given) and the distribution whose
// certificate is in the keychain.
func pickProfile(team, id, want, distribution string) (*profile, error) {
	return pickProfileFor(team, id, want, distribution, "")
}

// pickProfileFor is pickProfile for a profile that installs on the
// device udid too (if not "").
func pickProfileFor(team, id, want, distribution, udid string) (*profile, error) {
	return pickProfileOn(team, id, want, distribution, udid, "iOS")
}

// pickProfileOn is pickProfileFor for a platform's apps (iOS, tvOS).
func pickProfileOn(team, id, want, distribution, udid, platform string) (*profile, error) {
	ids := identities()
	var all []*profile
	for _, d := range profileDirs() {
		files, _ := filepath.Glob(filepath.Join(d, "*.mobileprovision"))
		for _, f := range files {
			if p, err := readProfile(f); err == nil {
				all = append(all, p)
			}
		}
	}
	if want != "" && strings.HasSuffix(want, ".mobileprovision") {
		p, err := readProfile(want)
		if err != nil {
			return nil, err
		}
		all = []*profile{p}
		want = ""
	}
	var best *profile
	bestScore := 0
	var near []string
	for _, p := range all {
		if want != "" && p.name != want && p.uuid != want {
			continue
		}
		score := p.matches(team, id)
		if score == 0 {
			continue
		}
		if !p.forPlatform(platform) {
			// An iOS profile for a tvOS build is close: the app's
			// tvOS one is another, made for the same app ID.
			if want != "" || platform != "iOS" && p.kind == distribution {
				on := strings.Join(p.platforms, ", ")
				if on == "" {
					on = "iOS"
				}
				near = append(near, fmt.Sprintf("%q (%s's, not %s's)", p.name, on, platform))
			}
			continue
		}
		if p.kind != distribution && want == "" {
			near = append(near, fmt.Sprintf("%q (%s)", p.name, p.kind))
			continue
		}
		if p.expires.Before(time.Now()) {
			near = append(near, fmt.Sprintf("%q (expired %s)", p.name, p.expires.Format("2006-01-02")))
			continue
		}
		if udid != "" && p.kind != "enterprise" && !slices.ContainsFunc(p.devices, func(d string) bool { return strings.EqualFold(d, udid) }) {
			near = append(near, fmt.Sprintf("%q (without the device %s)", p.name, udid))
			continue
		}
		for _, c := range p.certs {
			if name, ok := ids[c]; ok {
				p.identity, p.identityName = c, name // the SHA-1: names can be ambiguous
				if score > bestScore {
					best, bestScore = p, score
				}
				break
			}
		}
		if p.identity == "" {
			near = append(near, fmt.Sprintf("%q (its certificate isn't in the keychain)", p.name))
		}
	}
	if best != nil {
		return best, nil
	}
	msg := fmt.Sprintf("no %s provisioning profile for %s", distribution, id)
	if platform != "iOS" {
		msg = fmt.Sprintf("no %s %s provisioning profile for %s", platform, distribution, id)
	}
	if len(near) > 0 {
		sort.Strings(near)
		msg += "; close ones: " + strings.Join(near, ", ")
	}
	return nil, errors.New(msg + ". Make one for the app ID in Xcode (Settings › Accounts) or at developer.apple.com, or pass --profile")
}

// pickEnvironments signs with one value of each environment a profile
// allows several of (an Xcode team profile's App Attest: development and
// production), as Xcode does: development's for a development profile,
// else production's.
func pickEnvironments(t *iosToolchain, work, ent, kind string) error {
	js, err := exec.Command("plutil", "-convert", "json", "-o", "-", ent).Output()
	if err != nil {
		return nil // what codesign makes of it
	}
	var m map[string]any
	json.Unmarshal(js, &m)
	for k, v := range m {
		vs, ok := v.([]any)
		if !ok || !strings.HasSuffix(k, "-environment") || len(vs) == 0 {
			continue
		}
		pick, _ := vs[0].(string)
		for _, x := range vs {
			if s, _ := x.(string); s == "development" && kind == "development" || s == "production" && kind != "development" {
				pick = s
			}
		}
		if err := t.run(work, nil, "plutil", "-replace", plistKey(k), "-string", pick, ent); err != nil {
			return err
		}
	}
	return nil
}

// plistKey is a plist key as plutil's key paths take it: plutil reads a
// dot as a step into a dictionary, and entitlement names are full of them.
func plistKey(key string) string { return strings.ReplaceAll(key, ".", `\.`) }

// sign embeds the profile, signs the bundle (the app, or an extension in
// it), whose ID is id, with the profile's entitlements, the associated
// domains, the App Group group and the keychain group (each if not ""),
// and checks the signature.
func (p *profile) sign(t *iosToolchain, work, bundle, id string, domains []string, group, keychain string, need *appConfig) error {
	data, err := os.ReadFile(p.path)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(bundle, "embedded.mobileprovision"), data, 0o644); err != nil {
		return err
	}
	name := strings.TrimSuffix(filepath.Base(bundle), filepath.Ext(bundle))
	decoded := filepath.Join(work, name+".profile.plist")
	raw, err := exec.Command("security", "cms", "-D", "-i", p.path).Output()
	if err != nil {
		return err
	}
	os.WriteFile(decoded, raw, 0o644)
	ent := filepath.Join(work, name+".entitlements.plist")
	if err := t.run(work, nil, "plutil", "-extract", "Entitlements", "xml1", "-o", ent, decoded); err != nil {
		return err
	}
	// The capabilities the app's packages need (the app's, not its share
	// extension's): the profile's entitlements are what the app gets.
	if need != nil {
		if missing := need.missingEntitlements(ent); len(missing) > 0 {
			return fmt.Errorf("the profile %q lacks %s, which the app's packages need: turn the capabilities on for %s at developer.apple.com (Identifiers), then make the profile again",
				p.name, strings.Join(missing, ", "), id)
		}
	}
	// A wildcard profile's app ID becomes the app's.
	if err := t.run(work, nil, "plutil", "-replace", "application-identifier", "-string", p.team+"."+id, ent); err != nil {
		return err
	}
	if err := pickEnvironments(t, work, ent, p.kind); err != nil {
		return err
	}
	// iCloud's, as the app uses them (a profile's are wildcards).
	if err := signICloud(t, work, ent, p.team, need, p.name); err != nil {
		return err
	}
	// Universal links: the domains, which the profile must allow (the
	// Associated Domains capability of the app ID).
	if len(domains) > 0 {
		js, _ := json.Marshal(domains)
		if err := t.run(work, nil, "plutil", "-replace", plistKey("com.apple.developer.associated-domains"), "-json", string(js), ent); err != nil {
			return err
		}
	}
	// The App Group the app shares its files through (with its share
	// extension, widgets and Notification Service Extension): the profile
	// must have it (the App Groups capability of the app ID, with it).
	if group != "" {
		have, _ := exec.Command("plutil", "-extract", plistKey("com.apple.security.application-groups"), "json", "-o", "-", ent).Output()
		var groups []string
		json.Unmarshal(have, &groups)
		if !slices.Contains(groups, group) {
			return fmt.Errorf("the profile %q has no App Group %s, through which %s shares the app's files (its share target, widgets, Notification Service Extension): add the App Groups capability to %s, with %s, at developer.apple.com, then make the profile again", p.name, group, id, id, group)
		}
		js, _ := json.Marshal([]string{group})
		if err := t.run(work, nil, "plutil", "-replace", plistKey("com.apple.security.application-groups"), "-json", string(js), ent); err != nil {
			return err
		}
	}
	// The app's keychain group, first (the one items go to), for the app
	// and its share sheet: platform/secure's items are the same in both.
	if keychain != "" {
		if err := t.run(work, nil, "plutil", "-replace", "keychain-access-groups", "-json", `["`+keychain+`"]`, ent); err != nil {
			return err
		}
	}
	// asuka.toml's own (the app's, not an extension's), which the
	// profile must grant.
	if need != nil && id == need.ID && len(need.IOS.Entitlements) > 0 {
		have, err := profileEntitlements(p.path)
		if err != nil {
			return err
		}
		if err := signEntitlements(t, work, ent, need.IOS.Entitlements, have, p.team, p.name, id); err != nil {
			return err
		}
	}
	if err := t.run(work, nil, "codesign", "--force", "--sign", p.identity, "--entitlements", ent,
		"--generate-entitlement-der", bundle); err != nil {
		return err
	}
	return t.run(work, nil, "codesign", "--verify", "--deep", "--strict", bundle)
}
