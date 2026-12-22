package main

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/egoist/asuka/internal/pkgs"
)

// captureStdout runs f, returning what it printed.
func captureStdout(t *testing.T, f func() error) (string, error) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	done := make(chan []byte)
	go func() {
		b, _ := io.ReadAll(r)
		done <- b
	}()
	ferr := f()
	w.Close()
	os.Stdout = old
	return string(<-done), ferr
}

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(bytes.TrimSpace(out))
}

// A package published by a tag, added to an app by its line, updated
// when a newer tag comes, removed (rfcs/0019).
func TestPackageWorkflow(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	t.Setenv("ASUKA_PKG_CACHE", t.TempDir())
	root := t.TempDir()
	// Git's config the test's own, not the user's: its tags signed
	// (tag.gpgSign), by a program that asks for no key.
	config := "[user]\n\tname = t\n\temail = t@t\n"
	signs := runtime.GOOS != "windows"
	if signs {
		signer := filepath.Join(root, "signer")
		os.WriteFile(signer, []byte("#!/bin/sh\ncat >/dev/null\nprintf -- '-----BEGIN PGP SIGNATURE-----\\n\\ntest\\n-----END PGP SIGNATURE-----\\n'\necho '[GNUPG:] SIG_CREATED ' >&2\n"), 0o755)
		config += "[tag]\n\tgpgSign = true\n[gpg]\n\tprogram = " + signer + "\n"
	}
	os.WriteFile(filepath.Join(root, "gitconfig"), []byte(config), 0o644)
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(root, "gitconfig"))
	origin := filepath.Join(root, "origin.git")
	os.MkdirAll(origin, 0o755)
	gitIn(t, origin, "init", "-q", "--bare")

	pkg := filepath.Join(root, "charts")
	if err := newPackage(pkg); err != nil {
		t.Fatal(err)
	}
	// What asuka pkg check asks of a manifest: a description and a license.
	if _, err := captureStdout(t, func() error { return cmdPkgCheck([]string{pkg}) }); err == nil || !strings.Contains(err.Error(), "no description") {
		t.Fatalf("a manifest without a description: %v", err)
	}
	manifest := "name = \"charts\"\nversion = \"0.1.0\"\ndescription = \"Charts\"\nlicense = \"MIT\"\n"
	os.WriteFile(filepath.Join(pkg, "asuka.toml"), []byte(manifest), 0o644)
	out, err := captureStdout(t, func() error { return cmdPkgCheck([]string{pkg}) })
	if err != nil || !strings.Contains(out, "checked  charts 0.1.0: pure, its tests passed, every pub declaration documented") {
		t.Fatalf("pkg check: %v\n%s", err, out)
	}

	gitIn(t, pkg, "init", "-q")
	gitIn(t, pkg, "add", "-A")
	gitIn(t, pkg, "commit", "-q", "-m", "charts")
	gitIn(t, pkg, "remote", "add", "origin", "file://"+origin)
	out, err = captureStdout(t, func() error { return cmdPkgPublish([]string{pkg}) })
	if err != nil {
		t.Fatalf("publish: %v\n%s", err, out)
	}
	if signs && !strings.Contains(gitIn(t, pkg, "cat-file", "tag", "v0.1.0"), "BEGIN PGP SIGNATURE") {
		t.Error("the tag isn't signed, and git's config says to")
	}
	line := regexp.MustCompile(`asuka add (\S+)`).FindStringSubmatch(out)
	if line == nil || !strings.Contains(out, "tagged   v0.1.0") || !strings.HasSuffix(strings.Split(line[1], "#")[0], "@v0.1.0") {
		t.Fatalf("publish's output:\n%s", out)
	}
	if !strings.Contains(gitIn(t, origin, "tag"), "v0.1.0") {
		t.Fatal("the tag wasn't pushed")
	}
	// A version tagged already: an error, as the tag can't move.
	if _, err := captureStdout(t, func() error { return cmdPkgPublish([]string{pkg}) }); err == nil || !strings.Contains(err.Error(), "tagged already") {
		t.Errorf("publishing a tagged version: %v", err)
	}

	// The app adds it by the line publish printed: the same hash.
	app := filepath.Join(root, "app")
	os.MkdirAll(app, 0o755)
	os.WriteFile(filepath.Join(app, "asuka.toml"), []byte("name = \"app\"\n"), 0o644)
	os.WriteFile(filepath.Join(app, "app.asuka"), []byte("import charts\n\ntest \"uses it\" {\n  expect(charts.hello(\"x\").count() > 0)\n}\n"), 0o644)
	out, err = captureStdout(t, func() error { return cmdAdd([]string{"-C", app, line[1]}) })
	if err != nil || !strings.Contains(out, "added    charts = ") || !strings.Contains(out, "pure") {
		t.Fatalf("add: %v\n%s", err, out)
	}
	m, _ := pkgs.ReadManifest(app)
	if m.Dependencies["charts"] != line[1] {
		t.Fatalf("asuka.toml's line: %q, want %q", m.Dependencies["charts"], line[1])
	}
	if out, err := captureStdout(t, func() error { return cmdTest([]string{"--no-cache", app}) }); err != nil {
		t.Fatalf("the app's test: %v\n%s", err, out)
	}

	// A newer version: listed, then written.
	os.WriteFile(filepath.Join(pkg, "asuka.toml"), []byte(strings.Replace(manifest, "0.1.0", "0.2.0", 1)), 0o644)
	gitIn(t, pkg, "commit", "-q", "-am", "0.2.0")
	if out, err := captureStdout(t, func() error { return cmdPkgPublish([]string{pkg}) }); err != nil {
		t.Fatalf("publish 0.2.0: %v\n%s", err, out)
	}
	out, err = captureStdout(t, func() error { return cmdDepsUpdate([]string{"-C", app}) })
	if err != nil || !strings.Contains(out, "charts       v0.1.0 → v0.2.0") {
		t.Fatalf("update: %v\n%s", err, out)
	}
	if _, err := captureStdout(t, func() error { return cmdDepsUpdate([]string{"-C", app, "--yes"}) }); err != nil {
		t.Fatal(err)
	}
	m, _ = pkgs.ReadManifest(app)
	if !strings.Contains(m.Dependencies["charts"], "@v0.2.0#sha256:") {
		t.Fatalf("updated: %q", m.Dependencies["charts"])
	}
	if out, err := captureStdout(t, func() error { return cmdFetch([]string{"-C", app}) }); err != nil || !strings.Contains(out, "1 packages") {
		t.Errorf("fetch: %v %s", err, out)
	}
	if _, err := captureStdout(t, func() error { return cmdRemove([]string{"-C", app, "charts"}) }); err != nil {
		t.Fatal(err)
	}
	if m, _ = pkgs.ReadManifest(app); len(m.Dependencies) != 0 {
		t.Errorf("removed: %v", m.Dependencies)
	}
}

// A dependency that names platform code says so as it's added.
func TestAddSaysPlatformPackage(t *testing.T) {
	root := t.TempDir()
	dep := filepath.Join(root, "battery")
	os.MkdirAll(dep, 0o755)
	os.WriteFile(filepath.Join(dep, "asuka.toml"), []byte("name = \"battery\"\nversion = \"0.1.0\"\n"), 0o644)
	os.WriteFile(filepath.Join(dep, "battery.asuka"), []byte("import platform/clock\n\n/// How long it's been up.\npub fn uptime() -> Duration = clock.monotonic()\n"), 0o644)
	app := filepath.Join(root, "app")
	os.MkdirAll(app, 0o755)
	os.WriteFile(filepath.Join(app, "asuka.toml"), []byte("name = \"app\"\n"), 0o644)
	out, err := captureStdout(t, func() error { return cmdAdd([]string{"-C", app, "../battery"}) })
	if err != nil || !strings.Contains(out, "added    battery = \"../battery\"") || !strings.Contains(out, "a platform package: imports platform/clock (battery.asuka:1)") {
		t.Fatalf("add: %v\n%s", err, out)
	}
}
