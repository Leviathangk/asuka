package main

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/egoist/asuka/internal/androidsdk"
	androidHost "github.com/egoist/asuka/platform/android"
)

// fakeTree makes the files (slashed paths under root).
func fakeTree(t *testing.T, root string, files ...string) {
	t.Helper()
	for _, f := range files {
		p := filepath.Join(root, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

// A Windows PC as Android Studio leaves it, under paths with spaces: the
// toolchain is its tools by their Windows names, cgo's CC the NDK's
// clang.exe (quoted) with its target, and Gradle gradlew.bat with no
// property on its command line.
func TestAndroidToolchainWindows(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "Users", "Ada Lovelace")
	local := filepath.Join(home, "AppData", "Local")
	pf := filepath.Join(root, "Program Files")
	sdk := filepath.Join(local, "Android", "Sdk")
	fakeTree(t, sdk,
		"platform-tools/adb.exe",
		"emulator/emulator.exe",
		"ndk/26.3.11579264/toolchains/llvm/prebuilt/windows-x86_64/bin/clang.exe",
		"ndk/27.2.12479018/toolchains/llvm/prebuilt/windows-x86_64/bin/clang.exe",
	)
	fakeTree(t, pf, "Android/Android Studio/jbr/bin/java.exe")
	env := map[string]string{"LOCALAPPDATA": local, "ProgramFiles": pf, "ProgramW6432": pf}
	sys := androidsdk.System{GOOS: "windows", Home: home, Getenv: func(k string) string { return env[k] }}
	tc, err := newAndroidToolchainOn(sys, false)
	if err != nil {
		t.Fatal(err)
	}
	ndk := filepath.Join(sdk, "ndk", "27.2.12479018")
	clang := filepath.Join(ndk, "toolchains", "llvm", "prebuilt", "windows-x86_64", "bin", "clang.exe")
	for _, c := range []struct{ what, got, want string }{
		{"sdk", tc.sdk, sdk},
		{"ndk", tc.ndk, ndk},
		{"clang", tc.clang, clang},
		{"adb", tc.adb, filepath.Join(sdk, "platform-tools", "adb.exe")},
		{"emulator", tc.emulator, filepath.Join(sdk, "emulator", "emulator.exe")},
		{"JAVA_HOME", tc.javaHome, filepath.Join(pf, "Android", "Android Studio", "jbr")},
	} {
		if c.got != c.want {
			t.Errorf("%s: %q, want %q", c.what, c.got, c.want)
		}
	}

	// Gradle: the wrapper's batch file; the properties, whatever their
	// characters, in its environment.
	src := filepath.Join(root, "android-host")
	name, args, genv := tc.gradleCommand(src, []string{"ORG_GRADLE_PROJECT_asukaKeystorePassword=p%a&s\"s"},
		[]string{":app:bundleRelease", `-PasukaAppName=Tom & "Jerry" 100%`, "-PasukaManifest=" + filepath.Join(home, "x", "AndroidManifest.xml"), "-PasukaModules="})
	if want := filepath.Join(src, "gradlew.bat"); name != want {
		t.Errorf("gradle: %q, want %q", name, want)
	}
	if want := []string{"--console=plain", "--no-watch-fs", ":app:bundleRelease"}; !slices.Equal(args, want) {
		t.Errorf("gradle's arguments: %q, want %q", args, want)
	}
	for _, want := range []string{
		"ANDROID_HOME=" + sdk,
		"JAVA_HOME=" + filepath.Join(pf, "Android", "Android Studio", "jbr"),
		"ORG_GRADLE_PROJECT_asukaKeystorePassword=p%a&s\"s",
		`ORG_GRADLE_PROJECT_asukaAppName=Tom & "Jerry" 100%`,
		"ORG_GRADLE_PROJECT_asukaManifest=" + filepath.Join(home, "x", "AndroidManifest.xml"),
		"ORG_GRADLE_PROJECT_asukaModules=",
	} {
		if !slices.Contains(genv, want) {
			t.Errorf("gradle's environment %q has no %s", genv, want)
		}
	}
}

// On a Mac the same: gradlew, clang, adb by their own names.
func TestAndroidToolchainMac(t *testing.T) {
	home := t.TempDir()
	sdk := filepath.Join(home, "Library", "Android", "sdk")
	fakeTree(t, sdk, "platform-tools/adb", "ndk/27.2.12479018/toolchains/llvm/prebuilt/darwin-x86_64/bin/clang")
	sys := androidsdk.System{GOOS: "darwin", Home: home, Root: t.TempDir(), Getenv: func(string) string { return "" }}
	tc, err := newAndroidToolchainOn(sys, false)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(sdk, "platform-tools", "adb"); tc.adb != want {
		t.Errorf("adb: %q, want %q", tc.adb, want)
	}
	if name, _, _ := tc.gradleCommand("/h", nil, nil); name != filepath.Join("/h", "gradlew") {
		t.Errorf("gradle: %q", name)
	}
	if tc.javaHome != "" {
		t.Errorf("JAVA_HOME: %q, want none (gradlew's java)", tc.javaHome)
	}
}

func TestNoAndroidSDK(t *testing.T) {
	sys := androidsdk.System{GOOS: "windows", Home: t.TempDir(), Getenv: func(string) string { return "" }}
	if _, err := newAndroidToolchainOn(sys, false); err == nil || !strings.Contains(err.Error(), "ANDROID_HOME") {
		t.Errorf("no SDK: %v", err)
	}
}

// The host's Gradle wrapper for Windows is embedded with CRLF line ends
// (cmd.exe's labels need them), whatever git did to the checkout.
func TestGradlewBat(t *testing.T) {
	b, err := androidHost.Files.ReadFile("gradlew.bat")
	if err != nil {
		t.Fatal(err)
	}
	if n := bytes.Count(b, []byte("\n")); n == 0 || bytes.Count(b, []byte("\r\n")) != n {
		t.Errorf("gradlew.bat: %d lines, %d end in CRLF", n, bytes.Count(b, []byte("\r\n")))
	}
	if !bytes.Contains(b, []byte(`gradle\wrapper\gradle-wrapper.jar`)) {
		t.Error("gradlew.bat doesn't run the embedded wrapper")
	}
	if _, err := androidHost.Files.ReadFile("gradle/wrapper/gradle-wrapper.jar"); err != nil {
		t.Error(err)
	}
}

// The --aar build's manifest is the library's with AsukaActivity
// declared, and is XML that parses (Gradle's manifest merger refuses one
// with "--" in a comment).
func TestAARManifest(t *testing.T) {
	lib, err := androidHost.Files.ReadFile("asuka/src/main/AndroidManifest.xml")
	if err != nil {
		t.Fatal(err)
	}
	m := aarManifest(string(lib))
	if !strings.Contains(m, `android:name="dev.asuka.AsukaActivity"`) {
		t.Fatal("no AsukaActivity")
	}
	d := xml.NewDecoder(strings.NewReader(m))
	for {
		if _, err := d.Token(); err == io.EOF {
			break
		} else if err != nil {
			t.Fatalf("the manifest isn't XML: %v", err)
		}
	}
}

func TestAndroidABIs(t *testing.T) {
	namesOf := func(abis []androidABI) []string {
		out := make([]string, len(abis))
		for i, a := range abis {
			out[i] = a.abi
		}
		return out
	}
	// None given: all ABIs, in canonical order.
	got, err := androidABIsFor(nil)
	if err != nil || !slices.Equal(namesOf(got), []string{"arm64-v8a", "armeabi-v7a", "x86_64"}) {
		t.Fatalf("default: %v %v", got, err)
	}
	// Single ABI.
	got, err = androidABIsFor([]string{"arm64-v8a"})
	if err != nil || !slices.Equal(namesOf(got), []string{"arm64-v8a"}) {
		t.Fatalf("single: %v %v", got, err)
	}
	// Duplicates dropped, canonical order kept.
	got, err = androidABIsFor([]string{"x86_64", "arm64-v8a", "x86_64"})
	if err != nil || !slices.Equal(namesOf(got), []string{"arm64-v8a", "x86_64"}) {
		t.Fatalf("dedup: %v %v", got, err)
	}
	// Unknown ABI rejected.
	if _, err := androidABIsFor([]string{"arm64"}); err == nil || !strings.Contains(err.Error(), "arm64-v8a") {
		t.Fatalf("unknown: %v", err)
	}

	// Flag parsing: comma-separated and repeated.
	var o buildOptions
	fs := buildFlags(&o)
	if err := fs.parse([]string{"-t", "android", "--apk", "--abi", "x86_64, arm64-v8a", "--abi=armeabi-v7a"}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(o.abis, []string{"x86_64", "arm64-v8a", "armeabi-v7a"}) {
		t.Errorf("--abi parsed: %v", o.abis)
	}
	for _, bad := range [][]string{
		{"--abi", ""},
		{"--abi", ","},
		{"--abi", "mips"},
		{"--abi", "arm64-v8a,bogus"},
	} {
		var bo buildOptions
		if err := buildFlags(&bo).parse(bad); err == nil {
			t.Errorf("%q: expected error", bad)
		}
	}

	// cmdBuild rejects --abi without --apk or on non-Android targets.
	dir := t.TempDir()
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"-t", "android", "--abi", "arm64-v8a", dir}, "--abi goes with --apk"},
		{[]string{"-t", "android", "--apk", "--aar", "--abi", "arm64-v8a", dir}, "--abi goes with --apk"},
		{[]string{"-t", "android", "--apk", "--update", "--abi", "arm64-v8a", dir}, "--abi goes with --apk"},
		{[]string{"-t", "wearos", "--abi", "arm64-v8a", dir}, "--abi goes with --apk"},
		{[]string{"-t", "ios", "--abi", "arm64-v8a", dir}, "--abi is for --target android or wearos with --apk"},
		{[]string{"-t", "linux", "--abi", "arm64-v8a", dir}, "--abi is for --target android or wearos with --apk"},
	} {
		if err := cmdBuild(c.args); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("cmdBuild(%q): %v, want %q", c.args, err, c.want)
		}
	}

	// Direct buildAndroid rejects --abi without --apk.
	if err := buildAndroid(&asukaApp{cfg: &appConfig{}}, &buildOptions{abis: []string{"arm64-v8a"}}); err == nil || !strings.Contains(err.Error(), "--abi goes with --apk") {
		t.Errorf("buildAndroid without --apk: %v", err)
	}

	// Gradle app build script reads asukaAbis and filters ABIs.
	gradle, err := androidHost.Files.ReadFile("app/build.gradle.kts")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(gradle), `prop("asukaAbis")`) || !strings.Contains(string(gradle), "abiFilters") {
		t.Error("app/build.gradle.kts lacks asukaAbis abiFilters")
	}
}

func TestBuildAndroidABIsParallel(t *testing.T) {
	// Single ABI runs once without concurrency overhead.
	var got []string
	if err := buildAndroidABIs(androidABIs[:1], func(a androidABI) error {
		got = append(got, a.abi)
		return nil
	}); err != nil || !slices.Equal(got, []string{"arm64-v8a"}) {
		t.Fatalf("single: %v %v", got, err)
	}

	// Multiple ABIs run concurrently (up to min(len, NumCPU)): every
	// worker waits until the expected concurrent wave has started.
	wantWave := min(len(androidABIs), max(1, runtime.NumCPU()))
	var active, peak atomic.Int32
	ready := make(chan struct{})
	var closeOnce sync.Once
	var mu sync.Mutex
	var built []string
	err := buildAndroidABIs(androidABIs, func(a androidABI) error {
		n := active.Add(1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		if int(n) >= wantWave {
			closeOnce.Do(func() { close(ready) })
		}
		<-ready
		active.Add(-1)
		mu.Lock()
		built = append(built, a.abi)
		mu.Unlock()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if int(peak.Load()) < wantWave {
		t.Errorf("peak concurrency %d, want at least %d", peak.Load(), wantWave)
	}
	slices.Sort(built)
	if !slices.Equal(built, []string{"arm64-v8a", "armeabi-v7a", "x86_64"}) {
		t.Errorf("built: %v", built)
	}

	// Errors are returned in canonical abis order.
	errArm := errors.New("arm failed")
	errX64 := errors.New("x64 failed")
	err = buildAndroidABIs(androidABIs, func(a androidABI) error {
		switch a.abi {
		case "armeabi-v7a":
			return errArm
		case "x86_64":
			return errX64
		}
		return nil
	})
	if !errors.Is(err, errArm) || !strings.Contains(err.Error(), "armeabi-v7a") {
		t.Errorf("error ordering: %v, want armeabi-v7a: %v", err, errArm)
	}
}
