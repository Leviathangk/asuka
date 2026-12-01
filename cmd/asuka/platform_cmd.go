package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/asuka/internal/guide"
	"github.com/egoist/asuka/internal/nativegen"
	"github.com/egoist/asuka/internal/progress"
)

// cmdPlatform is asuka platform: generate, the glue between a platform
// package's platform declarations and its targets' code; add, a target's
// project for a package that has others.
func cmdPlatform(args []string) error {
	const use = `usage:
  asuka platform generate [--check] [--projects swift,android,web,desktop] [dir]
      write the glue between a platform package's platform declarations and its
      targets' code (made the first time, with stubs); --check: fail when it's stale
  asuka platform add <target>... [dir]
      a target's project for a platform package that has others, with a stub of what
      it declares: swift, android, web, desktop, or a target they serve (ios, mac,
      windows, linux...)`
	if len(args) == 0 {
		return errors.New(use)
	}
	switch args[0] {
	case "generate":
		return platformGenerateCmd(args[1:])
	case "add":
		return platformAddCmd(args[1:])
	case "-h", "--help", "help":
		fmt.Fprintln(progress.Stdout, use)
		return errHelp
	}
	return errors.New(use)
}

// moduleOf is the root of the module the directory is in.
func moduleOf(dir string) (string, error) {
	out, err := exec.Command("go", "-C", dir, "env", "GOMOD").Output()
	if err != nil {
		return "", err
	}
	mod := strings.TrimSpace(string(out))
	if mod == "" || mod == os.DevNull {
		return "", fmt.Errorf("%s isn't in a Go module", dir)
	}
	return filepath.Dir(mod), nil
}

func platformGenerateCmd(args []string) error {
	var check bool
	only := strings.Join(nativegen.Platforms, ",")
	fs := newFlagSet("platform generate", "[dir]")
	fs.about = "Writes the glue between the platform declarations of the platform package in dir (or\n" +
		"else of every platform package of dir's module; default: the working directory's) and\n" +
		"its targets' code: the Swift's, the Kotlin's, the JavaScript's, the desktop's C. A package\n" +
		"with no target's project yet gets them, each with a stub of what it declares to fill in\n" +
		"(asuka platform add makes one later). asuka dev and asuka build write the glue too;\n" +
		"commit it."
	fs.Bool(&check, "check", 0, "write nothing: fail when the glue isn't what the declarations say (CI)")
	fs.String(&only, "projects", 0, only, "the targets' projects a package without any gets: swift, android, web, desktop")
	if err := fs.parse(args); err != nil {
		return err
	}
	projects, err := projectsOf("--projects", only)
	if err != nil {
		return err
	}

	dir := fs.Arg(0)
	if dir == "" {
		dir = "."
	}
	// A platform package's directory: it; else its module's.
	dirs := []string{mustAbs(dir)}
	if !hasDirectives(dir) {
		mod, err := moduleOf(dir)
		if err != nil {
			return err
		}
		if dirs, err = nativeDirs(mod); err != nil {
			return err
		}
	}
	var stale []string
	for _, d := range dirs {
		p, err := nativegen.LoadAsuka(d)
		if err != nil {
			return err
		}
		if p == nil {
			continue
		}
		if check {
			s, err := nativegen.Stale(p)
			if err != nil {
				return err
			}
			for _, f := range s {
				stale = append(stale, filepath.Join(rel(d), f))
			}
			continue
		}
		if !hasProject(d) {
			for _, project := range projects {
				if err := makeProject(d, p, project); err != nil {
					return err
				}
			}
		}

		wrote, err := nativegen.Write(p)
		if err != nil {
			return err
		}
		for _, w := range wrote {
			fmt.Fprintf(progress.Stdout, "asuka: wrote %s\n", filepath.Join(rel(d), w))
		}
	}
	if len(stale) > 0 {
		return fmt.Errorf("stale (asuka platform generate):\n  %s", strings.Join(stale, "\n  "))
	}
	return nil
}

// platformAddCmd is asuka platform add: targets' projects for the
// platform package in dir that has others, each with a stub of what it
// declares (as generate makes them the first time), then its glue. A
// project that's there is left as it is.
func platformAddCmd(args []string) error {
	fs := newFlagSet("platform add", "<target>... [dir]")
	fs.about = "Makes targets' projects for the platform package in dir (default: the working\n" +
		"directory), one that has others, each with a stub of what it declares to fill in, and\n" +
		"writes their glue: swift, android, web, desktop, or a target they serve (ios and mac:\n" +
		"swift; windows and linux: desktop). A project that's there is left as it is."
	if err := fs.parse(args); err != nil {
		return err
	}
	names, dir := fs.Args(), "."
	if n := len(names); n > 1 && isDir(names[n-1]) {
		names, dir = names[:n-1], names[n-1]
	}
	if len(names) == 0 {
		return errors.New("usage: asuka platform add <target>... [dir]: swift, android, web, desktop, or ios, mac, windows, linux...")
	}
	projects, err := projectsOf("add", strings.Join(names, ","))
	if err != nil {
		return err
	}
	p, err := nativegen.LoadAsuka(dir)
	if err != nil {
		return err
	}
	if p == nil {
		return fmt.Errorf("%s declares no platform code (a platform interface or component): a target's project is for a platform package", dir)
	}
	for _, project := range projects {
		if nativegen.HasPlatform(dir, project) {
			fmt.Fprintf(progress.Stdout, "asuka: %s has its %s project already\n", rel(mustAbs(dir)), project)
			continue
		}
		if err := makeProject(dir, p, project); err != nil {
			return err
		}
		fmt.Fprintf(progress.Stdout, "asuka: made %s's %s project\n", rel(mustAbs(dir)), project)
	}
	wrote, err := nativegen.Write(p)
	if err != nil {
		return err
	}
	for _, w := range wrote {
		fmt.Fprintf(progress.Stdout, "asuka: wrote %s\n", filepath.Join(rel(mustAbs(dir)), w))
	}
	return nil
}

// projectsOf reads a list of projects (swift, android, web, desktop), or
// of the targets they serve (ios: swift), comma separated, each once.
func projectsOf(flag, list string) ([]string, error) {
	of := map[string]string{
		"ios": "swift", "mac": "swift", "macos": "swift", "tvos": "swift", "watchos": "swift",
		"android": "android", "wearos": "android", "web": "web", "windows": "desktop", "linux": "desktop",
	}
	var out []string
	for _, x := range strings.Split(list, ",") {
		x = strings.TrimSpace(x)
		if x == "" {
			continue
		}
		p := x
		if q, ok := of[x]; ok {
			p = q
		}
		if !slices.Contains(nativegen.Platforms, p) {
			return nil, fmt.Errorf("%s: no target %q: %s, or a target they serve (ios, mac, android, web, windows, linux...)", flag, x, strings.Join(nativegen.Platforms, ", "))
		}
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out, nil
}

// hasProject reports whether the package in dir has a target's project.
func hasProject(dir string) bool {
	for _, p := range nativegen.Platforms {
		if nativegen.HasPlatform(dir, p) {
			return true
		}
	}
	return false
}

// newPackage makes a package in dir (asuka pkg new): its asuka.toml and
// its Asuka, a function and its test block. A platform package is one
// whose Asuka declares platform code: asuka platform generate makes its
// targets' projects then.
func newPackage(dir string) error {
	if entries, err := os.ReadDir(dir); err == nil && len(entries) > 0 {
		return fmt.Errorf("%s is not empty", dir)
	}
	name := goIdent(filepath.Base(mustAbs(dir)))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	toml := fmt.Sprintf("name = %q\nversion = \"0.1.0\"\n", name)
	if err := os.WriteFile(filepath.Join(dir, "asuka.toml"), []byte(toml), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte(guide.AgentsMD(guide.Library)), 0o644); err != nil {
		return err
	}
	src := fmt.Sprintf(`// Package %[1]s greets: what an app or another package imports as
// import %[1]s, once it's a dependency (asuka add).

/// Greets name.
pub fn hello(name: string) -> string = "Hello, {name}"

test "greets" {
  expect(hello("Ada") == "Hello, Ada")
}
`, name)
	if err := os.WriteFile(filepath.Join(dir, name+".asuka"), []byte(src), 0o644); err != nil {
		return err
	}
	fmt.Fprintf(progress.Stdout, "asuka: made %s\n\n  cd %s\n  asuka test    # its test blocks\n", dir, dir)
	return nil
}

// makeProject writes a target's project for the platform package p in
// dir: its build file (a Swift package, a Gradle module), and a stub of
// what the package declares to fill in (nativegen.Stub).
func makeProject(dir string, p *nativegen.Package, project string) error {
	name := p.Name
	write := func(rel, content string) error {
		path := filepath.Join(dir, rel)
		if exists(path) {
			return nil // the package's own: never written over
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		fmt.Fprintf(progress.Stdout, "asuka: wrote %s\n", filepath.Join(rel))
		return os.WriteFile(path, []byte(content), 0o644)
	}
	switch project {
	case "swift":
		if err := write("Package.swift", fmt.Sprintf(`// swift-tools-version:5.9
// The %[1]s package's Swift, for iOS and macOS: the Asuka CLI builds it
// with the apps that import the package. Its dependencies (Swift
// packages) go here, as any package's.
import PackageDescription

let package = Package(
    name: "%[2]sNative",
    platforms: [.iOS("16.0"), .macOS("11.0")],
    products: [.library(name: "%[2]sNative", targets: ["%[2]sNative"])],
    dependencies: [
        .package(url: "https://github.com/egoist/asuka", from: "0.1.0"),
    ],
    targets: [
        .target(name: "%[2]sNative", dependencies: [.product(name: "Asuka", package: "asuka")], path: "swift"),
    ]
)
`, name, upperCamelName(name))); err != nil {
			return err
		}
	case "android":
		if err := write(filepath.Join("android", "build.gradle.kts"), fmt.Sprintf(`// The %[1]s package's Kotlin for Android: a library module the Asuka CLI
// builds into the apps that import the package. Its Kotlin is in its
// namespace; its dependencies (Maven's) go here, its permissions and
// services in src/main/AndroidManifest.xml.
plugins {
    id("com.android.library")
    id("org.jetbrains.kotlin.android")
}

android {
    namespace = "%[2]s"
}

dependencies {
}
`, name, nativegen.KotlinPackage(p.Path))); err != nil {
			return err
		}
	}
	rel, src := nativegen.Stub(p, project)
	return write(rel, string(src))
}

// goIdent is a directory's name as a package name.
func goIdent(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' && b.Len() > 0 {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "native"
	}
	return b.String()
}

func upperCamelName(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func mustAbs(p string) string {
	a, err := filepath.Abs(p)
	if err != nil {
		return p
	}
	return a
}
