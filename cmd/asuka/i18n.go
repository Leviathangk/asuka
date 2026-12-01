package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/egoist/asuka/i18n"
	"github.com/egoist/asuka/internal/appbuild"
	"github.com/egoist/asuka/internal/i18ngen"
	"github.com/egoist/asuka/internal/l10n"
	"github.com/egoist/asuka/internal/progress"
)

// i18nConfig is asuka.toml's i18n: where the app's catalogs are. An app
// with a locales directory of catalogs needs none of it.
//
//	[i18n]
//	dir = "locales"
//	source = "en"
type i18nConfig struct {
	// Dir holds a catalog per language, named after its BCP 47 tag: en.json,
	// de.json, zh-Hans.json (default: locales).
	Dir string `json:"dir"`
	// Source is the language the app is written in: its catalog has every
	// message, and the others fall back to it (default: en, or the only
	// catalog there is).
	Source string `json:"source"`
}

// devLang and devDirection are asuka dev's --lang and --dir: built into the app
// for this run.
var devLang, devDirection string

// setDevLocale checks asuka dev's --lang and --dir.
func setDevLocale(lang, dir string) error {
	if lang != "" {
		if i18n.Normalize(lang) == "" {
			return fmt.Errorf("--lang %q is not a language tag (try de, zh-Hans, or the pseudo locales en-XA and ar-XB)", lang)
		}
		devLang = i18n.Normalize(lang)
	}
	if dir != "" && dir != "rtl" && dir != "ltr" {
		return fmt.Errorf("--dir %q: want rtl or ltr", dir)
	}
	devDirection = dir
	// Compiled into the module, which every platform's player runs.
	appbuild.DevLang, appbuild.DevDirection = devLang, devDirection
	return nil
}

// useI18nDefaults finds the app's catalogs when asuka.toml doesn't say where
// they are, and fills in what it leaves out.
func (c *appConfig) useI18nDefaults(dir string) {
	c.dir = dir
	if c.I18n == nil {
		if m, _ := filepath.Glob(filepath.Join(dir, "locales", "*.json")); len(m) == 0 {
			return
		}
		c.I18n = &i18nConfig{}
	}
	if c.I18n.Dir == "" {
		c.I18n.Dir = "locales"
	}
	if c.I18n.Source == "" {
		c.I18n.Source = "en"
		m, _ := filepath.Glob(filepath.Join(c.i18nDir(), "*.json"))
		if len(m) == 1 {
			c.I18n.Source = strings.TrimSuffix(filepath.Base(m[0]), ".json")
		}
	}
}

func (c *appConfig) i18nDir() string { return filepath.Join(c.dir, c.I18n.Dir) }

// framework is Asuka's own catalog, whose messages the keys "asuka.<key>" of
// apps change.
var framework = sync.OnceValues(func() (*i18ngen.Catalog, error) {
	cat, diags, err := i18ngen.Load(l10n.FS(), i18ngen.Options{Dir: "asuka", Source: "en", Namespace: l10n.Namespace})
	if err == nil && diags.Errors() > 0 {
		err = diags.Err()
	}
	return cat, err
})

// loadCatalogs reads and checks the app's catalogs.
func (c *appConfig) loadCatalogs() (*i18ngen.Catalog, i18ngen.Diagnostics, error) {
	dir := c.i18nDir()
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return nil, nil, fmt.Errorf("i18n: %s: no such directory", c.I18n.Dir)
	}
	lib, err := framework()
	if err != nil {
		return nil, nil, err
	}
	return i18ngen.Load(os.DirFS(dir), i18ngen.Options{
		Dir: filepath.ToSlash(c.I18n.Dir), Source: c.I18n.Source,
		Libraries: map[string]*i18ngen.Catalog{l10n.Namespace: lib},
	})
}

func plural(n int, one, other string) string {
	if n == 1 {
		return one
	}
	return other
}

// warnDevLang says when --lang asks for a language the app has no catalog of,
// which then shows its own.
func warnDevLang(c *appConfig) {
	if devLang == "" || i18n.IsPseudo(devLang) {
		return
	}
	langs := []string{}
	if c.I18n != nil {
		if cat, _, err := c.loadCatalogs(); err == nil && cat != nil {
			langs = cat.Languages
		}
	}
	if i18n.Match([]string{devLang}, langs) == "" {
		fmt.Fprintf(progress.Stderr, "asuka: the app isn't in %s, so --lang %s shows its own language; try --dir rtl to see it right to left, or the pseudo locale --lang ar-XB\n", devLang, devLang)
	}
}

// cmdGenerate is asuka generate: what the app's sources need made of its
// other files. The compiler reads the catalogs itself (tr), so for them it
// checks them, as asuka dev and asuka build do.
func cmdGenerate(args []string) error {
	fs := newFlagSet("generate", "[dir]")
	fs.about = "Checks the app's catalogs, as asuka dev and asuka build do: the compiler reads them itself\n(tr.key(…)), so nothing is written. Errors exit 1, warnings don't."
	if err := fs.parse(args); err != nil {
		return err
	}
	c, err := configOf(fs.Arg(0))
	if err != nil {
		return err
	}
	return c.checkCatalogs(progress.Stdout)
}

func configOf(dir string) (*appConfig, error) {
	if dir == "" {
		dir = "."
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	c, err := loadConfig(abs)
	if err != nil {
		return nil, err
	}
	if c.I18n == nil {
		return nil, errors.New("the app has no catalogs: run asuka i18n init")
	}
	return c, nil
}

// cmdI18n is asuka i18n.
func cmdI18n(args []string) error {
	const usage = `usage:
  asuka i18n init [--source en] [dir]   start the app's catalogs: locales/en.json
  asuka i18n add <tag>... [--dir dir]   add languages, each with the source's messages to translate
  asuka i18n check [dir]                check the catalogs: errors exit 1, warnings don't
`
	if len(args) == 0 {
		fmt.Fprint(progress.Stderr, usage)
		return errors.New("i18n: which subcommand?")
	}
	switch args[0] {
	case "init":
		return i18nInit(args[1:])
	case "add":
		return i18nAdd(args[1:])
	case "check":
		return i18nCheck(args[1:])
	case "-h", "--help", "help":
		fmt.Fprint(progress.Stdout, usage)
		return nil
	}
	fmt.Fprint(progress.Stderr, usage)
	return fmt.Errorf("i18n: unknown subcommand %q", args[0])
}

func i18nCheck(args []string) error {
	fs := newFlagSet("i18n check", "[dir]")
	fs.about = "Checks the catalogs: errors exit 1, warnings don't."
	if err := fs.parse(args); err != nil {
		return err
	}
	c, err := configOf(fs.Arg(0))
	if err != nil {
		return err
	}
	return c.checkCatalogs(progress.Stdout)
}

// checkCatalogs checks the app's catalogs, printing their problems (to
// w) and a summary; errors are the error. The compiler checks them the
// same way, and what tr's calls say of them.
func (c *appConfig) checkCatalogs(w io.Writer) error {
	cat, diags, err := c.loadCatalogs()
	if err != nil {
		return err
	}
	for _, d := range diags {
		fmt.Fprintln(w, d)
	}
	if n := diags.Errors(); n > 0 {
		return fmt.Errorf("%d %s in the catalogs in %s", n, plural(n, "error", "errors"), c.I18n.Dir)
	}
	fmt.Fprintf(w, "%d %s in %s\n", len(cat.Keys), plural(len(cat.Keys), "message", "messages"), strings.Join(cat.Languages, ", "))
	return nil
}

func i18nInit(args []string) error {
	fs := newFlagSet("i18n init", "[dir]")
	fs.about = "Starts the app's catalogs: locales/<source>.json, whose messages the app says with tr."
	var source string
	fs.String(&source, "source", 0, "en", "the `language` the app is written in")
	if err := fs.parse(args); err != nil {
		return err
	}
	tag := i18n.Normalize(source)
	if tag == "" || i18n.IsPseudo(tag) {
		return fmt.Errorf("--source %q is not a language", source)
	}
	dir := fs.Arg(0)
	if dir == "" {
		dir = "."
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	locales := filepath.Join(abs, "locales")
	file := filepath.Join(locales, tag+".json")
	if _, err := os.Stat(file); err == nil {
		return fmt.Errorf("%s exists", file)
	}
	if err := os.MkdirAll(locales, 0o755); err != nil {
		return err
	}
	starter := fmt.Sprintf(`{
  "@@locale": %q,
  "appTitle": "Hello",
  "@appTitle": {"description": "What the app calls itself on its first screen."}
}
`, tag)
	if err := os.WriteFile(file, []byte(starter), 0o644); err != nil {
		return err
	}
	c, err := loadConfig(abs)
	if err != nil {
		return err
	}
	if c.I18n.Source != tag {
		return fmt.Errorf("the source language is %s, as asuka.toml says", c.I18n.Source)
	}
	if err := c.checkCatalogs(io.Discard); err != nil {
		return err
	}
	fmt.Fprintf(progress.Stdout, "wrote %s: say its messages with tr, as Text(tr.appTitle())\n", filepath.Join("locales", tag+".json"))
	return nil
}

func i18nAdd(args []string) error {
	fs := newFlagSet("i18n add", "<tag>...")
	fs.about = "Adds languages to the catalogs, each with the source's messages to translate."
	var dir string
	fs.String(&dir, "dir", 'C', ".", "the app's `directory`")
	if err := fs.parse(args); err != nil {
		return err
	}
	tags := fs.Args()
	if len(tags) == 0 {
		return errors.New("i18n add: which languages? asuka i18n add de zh-Hans")
	}
	c, err := configOf(dir)
	if err != nil {
		return err
	}
	cat, _, err := c.loadCatalogs()
	if err != nil {
		return err
	}
	src := cat.Files[cat.Source]
	for _, t := range tags {
		tag := i18n.Normalize(t)
		if tag == "" || i18n.IsPseudo(tag) {
			return fmt.Errorf("%q is not a language tag (try de or zh-Hans; pseudo locales need no catalog)", t)
		}
		file := filepath.Join(c.i18nDir(), tag+".json")
		if _, err := os.Stat(file); err == nil {
			return fmt.Errorf("%s exists", file)
		}
		var b strings.Builder
		fmt.Fprintf(&b, "{\n  \"@@locale\": %q", tag)
		for _, k := range src.Keys {
			key, _ := json.Marshal(k)
			val, _ := json.Marshal(src.Messages[k])
			fmt.Fprintf(&b, ",\n  %s: %s", key, val)
		}
		b.WriteString("\n}\n")
		if err := os.WriteFile(file, []byte(b.String()), 0o644); err != nil {
			return err
		}
		fmt.Fprintf(progress.Stdout, "wrote %s with the source's %d messages to translate\n", filepath.Join(c.I18n.Dir, tag+".json"), len(src.Keys))
	}
	return c.checkCatalogs(io.Discard)
}

// catalogStrings returns what the catalogs say for packaging, by language
// then key, of the keys "asuka.<key>" of the app's catalogs. It's nil without
// catalogs. Packaging has checked them as it built.
func (c *appConfig) catalogStrings() (langs []string, source string, byLang map[string]map[string]string) {
	if c.I18n == nil {
		return nil, "", nil
	}
	cat, _, err := c.loadCatalogs()
	if err != nil || cat == nil {
		return nil, "", nil
	}
	byLang = map[string]map[string]string{}
	for _, tag := range cat.Languages {
		m := map[string]string{}
		for k, v := range cat.Files[tag].Messages {
			if name, ok := strings.CutPrefix(k, l10n.Namespace+"."); ok && i18ngen.IsPackagingKey(name) {
				m[name] = v
			}
		}
		byLang[tag] = m
	}
	return cat.Languages, cat.Source, byLang
}

// plistLocalizations adds Info.plist's languages to m: which languages the
// app is in, which makes UIKit and AppKit say their own words and lay out in
// them, Settings offer the app's language, and the App Store list them.
func (c *appConfig) plistLocalizations(m map[string]any) {
	langs, source, _ := c.catalogStrings()
	if len(langs) == 0 {
		return
	}
	m["CFBundleDevelopmentRegion"] = source
	m["CFBundleLocalizations"] = langs
}

// plistLocalizationKeys are plistLocalizations as XML, for the Info.plist of
// a development build, which is a template.
func (c *appConfig) plistLocalizationKeys() string {
	langs, source, _ := c.catalogStrings()
	if len(langs) == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "<key>CFBundleDevelopmentRegion</key><string>%s</string>\n<key>CFBundleLocalizations</key><array>", html.EscapeString(source))
	for _, l := range langs {
		fmt.Fprintf(&b, "<string>%s</string>", html.EscapeString(l))
	}
	b.WriteString("</array>\n")
	return b.String()
}

// writeLprojs writes a <tag>.lproj per language into dir, a bundle's
// resources. InfoPlist.strings has the app's name and the purpose strings of
// protected resources in the language (asuka.appName,
// asuka.NSCameraUsageDescription...), and Localizable.strings the titles of
// its shortcuts and the names of its widgets, which their Swift looks up by
// their source language's. A language needs its lproj even when these say
// nothing: it's how iOS knows the bundle is in it.
func (c *appConfig) writeLprojs(dir string) error {
	langs, source, byLang := c.catalogStrings()
	for _, tag := range langs {
		lproj := filepath.Join(dir, tag+".lproj")
		if err := os.MkdirAll(lproj, 0o755); err != nil {
			return err
		}
		var info, loc strings.Builder
		keys := make([]string, 0, len(byLang[tag]))
		for k := range byLang[tag] {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			v := byLang[tag][k]
			switch {
			case k == "appName":
				fmt.Fprintf(&info, "%s = %s;\n%s = %s;\n", stringsQuote("CFBundleDisplayName"), stringsQuote(v), stringsQuote("CFBundleName"), stringsQuote(v))
			case strings.HasPrefix(k, "NS"):
				fmt.Fprintf(&info, "%s = %s;\n", stringsQuote(k), stringsQuote(v))
			case k != "appDescription":
				if orig := c.packagingSource(k, byLang[source]); orig != "" {
					fmt.Fprintf(&loc, "%s = %s;\n", stringsQuote(orig), stringsQuote(v))
				}
			}
		}
		if err := os.WriteFile(filepath.Join(lproj, "InfoPlist.strings"), []byte(info.String()), 0o644); err != nil {
			return err
		}
		if loc.Len() > 0 {
			if err := os.WriteFile(filepath.Join(lproj, "Localizable.strings"), []byte(loc.String()), 0o644); err != nil {
				return err
			}
		}
	}
	return nil
}

// packagingSource returns what a packaging key says in asuka.toml, which is
// what Swift looks up: a shortcut's title or a widget's name or description.
func (c *appConfig) packagingSource(key string, source map[string]string) string {
	if v, ok := strings.CutPrefix(key, "shortcut."); ok {
		for _, s := range c.Shortcuts {
			if s.ID == v {
				return s.Title
			}
		}
	}
	if v, ok := strings.CutPrefix(key, "widget."); ok {
		kind, field, _ := strings.Cut(v, ".")
		for _, w := range c.Widgets {
			if w.Kind == kind {
				if field == "description" {
					return w.Description
				}
				return w.Name
			}
		}
	}
	return source[key]
}

// stringsQuote quotes s for a .strings file.
func stringsQuote(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	s = strings.ReplaceAll(s, "\n", `\n`)
	return `"` + s + `"`
}

// androidQualifier is the resource qualifier of a language: values-b+zh+Hant.
func androidQualifier(tag string) string { return "b+" + strings.ReplaceAll(tag, "-", "+") }

// androidHasLocales reports whether the app has catalogs, for the manifest's
// localeConfig.
func (c *appConfig) androidHasLocales() bool { return c != nil && c.I18n != nil }

// androidLabel is the app's android:label: its localized resource when any
// language names it, else its name. Android resource strings can't hold a
// bare @ or ?, which xmlText escapes.
func (c *appConfig) androidLabel() string {
	_, _, byLang := c.catalogStrings()
	for _, m := range byLang {
		if m["appName"] != "" {
			return "@string/asuka_app_name"
		}
	}
	return c.Name
}

// androidLocaleRes writes the languages' resources: the locale config that
// offers the app's language in Android 13's settings, the app's name in each,
// and its widgets' and shortcuts' names.
func (c *appConfig) androidLocaleRes(res string) (bool, error) {
	langs, _, byLang := c.catalogStrings()
	if len(langs) == 0 {
		return false, nil
	}
	var cfg strings.Builder
	cfg.WriteString("<?xml version=\"1.0\" encoding=\"utf-8\"?>\n<locale-config xmlns:android=\"http://schemas.android.com/apk/res/android\">\n")
	for _, tag := range langs {
		fmt.Fprintf(&cfg, "    <locale android:name=%q />\n", tag)
	}
	cfg.WriteString("</locale-config>\n")
	if err := os.MkdirAll(filepath.Join(res, "xml"), 0o755); err != nil {
		return false, err
	}
	if err := os.WriteFile(filepath.Join(res, "xml", "asuka_locales_config.xml"), []byte(cfg.String()), 0o644); err != nil {
		return false, err
	}
	write := func(qualifier string, strs map[string]string) error {
		if len(strs) == 0 {
			return nil
		}
		names := make([]string, 0, len(strs))
		for k := range strs {
			names = append(names, k)
		}
		sort.Strings(names)
		var b strings.Builder
		b.WriteString("<?xml version=\"1.0\" encoding=\"utf-8\"?>\n<resources>\n")
		for _, k := range names {
			fmt.Fprintf(&b, "    <string name=\"%s\">%s</string>\n", k, xmlText(strs[k]))
		}
		b.WriteString("</resources>\n")
		d := filepath.Join(res, qualifier)
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(d, "asuka_i18n.xml"), []byte(b.String()), 0o644)
	}
	if c.androidLabel() != c.Name {
		if err := write("values", map[string]string{"asuka_app_name": c.Name}); err != nil {
			return false, err
		}
	}
	for _, tag := range langs {
		strs := map[string]string{}
		for k, v := range byLang[tag] {
			switch {
			case k == "appName":
				strs["asuka_app_name"] = v
			case strings.HasPrefix(k, "shortcut."):
				strs["asuka_shortcut_"+resName(strings.TrimPrefix(k, "shortcut."))] = v
			case strings.HasPrefix(k, "widget."):
				kind, field, ok := strings.Cut(strings.TrimPrefix(k, "widget."), ".")
				if ok && (field == "name" || field == "description") {
					strs["asuka_widget_"+resName(kind)+"_"+field] = v
				}
			}
		}
		if err := write("values-"+androidQualifier(tag), strs); err != nil {
			return false, err
		}
	}
	return true, nil
}
