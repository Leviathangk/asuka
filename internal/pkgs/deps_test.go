package pkgs

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseDep(t *testing.T) {
	hash := "sha256:" + strings.Repeat("ab", 32)
	for _, c := range []struct {
		spec string
		want Dep
		err  string
	}{
		{"https://github.com/acme/charts@v1.3.0#" + hash, Dep{Key: "charts", Repo: "https://github.com/acme/charts", Ref: "v1.3.0", Hash: hash}, ""},
		{"https://github.com/acme/mono@v2.0.1/icons#" + hash, Dep{Key: "charts", Repo: "https://github.com/acme/mono", Ref: "v2.0.1", Sub: "icons", Hash: hash}, ""},
		{"https://git.example.com/me/charts.git@3f9a2c1", Dep{Key: "charts", Repo: "https://git.example.com/me/charts", Ref: "3f9a2c1"}, ""},
		{"../charts", Dep{Key: "charts", Path: "../charts"}, ""},
		{"https://github.com/acme/charts", Dep{}, "@ and a tag"},
		{"https://github.com/acme/charts@v1#sha256:12", Dep{}, "64 hex digits"},
		{"github.com/acme/charts@v1", Dep{}, "a repository's URL"},
		{"https://github.com/acme/mono@v1/../x#" + hash, Dep{}, "isn't inside"},
		{"", Dep{}, "an empty dependency"},
	} {
		d, err := ParseDep("charts", c.spec)
		if c.err != "" {
			if err == nil || !strings.Contains(err.Error(), c.err) {
				t.Errorf("%q: %v, want %q", c.spec, err, c.err)
			}
			continue
		}
		if err != nil || d != c.want {
			t.Errorf("%q: %+v %v, want %+v", c.spec, d, err, c.want)
		}
		if d.String() != c.spec && !strings.HasSuffix(c.spec, ".git@3f9a2c1") {
			t.Errorf("%q: String %q", c.spec, d.String())
		}
	}
	if _, err := ParseDep("ui-kit", "../x"); err == nil {
		t.Error("a key that isn't a word: no error")
	}
	if d, _ := ParseDep("icons", "https://github.com/acme/mono@v2.0.1/icons"); d.gitRef() != "icons/v2.0.1" {
		t.Errorf("a directory's tag: %s", d.gitRef())
	}
}

// The files' hash: by path and contents, whatever the order they're
// written in or their times, without .git.
func TestHashDir(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	write := func(dir, name, text string) {
		p := filepath.Join(dir, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(a, "asuka.toml", "name = \"x\"\n")
	write(a, "src/x.asuka", "fn f() {}\n")
	write(b, "src/x.asuka", "fn f() {}\n")
	write(b, "asuka.toml", "name = \"x\"\n")
	write(b, ".git/HEAD", "ref: refs/heads/main\n")
	ha, _ := HashDir(a)
	hb, _ := HashDir(b)
	if ha != hb || !strings.HasPrefix(ha, "sha256:") || len(ha) != 71 {
		t.Fatalf("%s %s", ha, hb)
	}
	write(b, "src/x.asuka", "fn f() { }\n")
	if hc, _ := HashDir(b); hc == ha {
		t.Error("a changed file, the same hash")
	}
}

// repo is a git repository of a package, tagged at each version with
// what files says: its URL (file://).
func repo(t *testing.T, name string, versions map[string]map[string]string) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir := t.TempDir()
	git := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t",
			"GIT_CONFIG_GLOBAL="+os.DevNull) // not the user's, which may sign tags
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-q")
	for _, v := range []string{"v1.0.0", "v1.1.0", "v2.0.0"} {
		files, ok := versions[v]
		if !ok {
			continue
		}
		for n, text := range files {
			p := filepath.Join(dir, filepath.FromSlash(n))
			os.MkdirAll(filepath.Dir(p), 0o755)
			os.WriteFile(p, []byte(text), 0o644)
		}
		git("add", "-A")
		git("commit", "-q", "-m", v)
		git("tag", v)
	}
	return "file://" + dir
}

func TestFetchAndGraph(t *testing.T) {
	t.Setenv("ASUKA_PKG_CACHE", t.TempDir())
	colors := repo(t, "colors", map[string]map[string]string{
		"v1.0.0": {"asuka.toml": "name = \"colors\"\n", "colors.asuka": "pub let red = 1\n"},
		"v2.0.0": {"colors.asuka": "pub let red = 2\n"},
	})
	if tags, err := Tags(colors, ""); err != nil || strings.Join(tags, " ") != "v2.0.0 v1.0.0" {
		t.Fatalf("tags: %v %v", tags, err)
	}
	hashOf := func(ref string) string {
		d, _ := ParseDep("colors", colors+"@"+ref)
		dir, h, err := Download(d)
		if err != nil {
			t.Fatal(err)
		}
		os.RemoveAll(dir)
		return h
	}
	h1, h2 := hashOf("v1.0.0"), hashOf("v2.0.0")
	if h1 == h2 {
		t.Fatal("two versions, one hash")
	}
	line := func(ref, h string) string { return colors + "@" + ref + "#" + h }

	// The app names it: fetched into the cache, by hash.
	app := t.TempDir()
	os.WriteFile(filepath.Join(app, "asuka.toml"), []byte("name = \"app\"\n\n[dependencies]\ncolors = \""+line("v1.0.0", h1)+"\"\n"), 0o644)
	g, err := LoadGraph(app)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(g.Dirs["colors"], "colors.asuka")); string(b) != "pub let red = 1\n" {
		t.Errorf("colors: %q", b)
	}
	im := NewImports(app)
	if id, dir, err := im.Resolve("", "colors"); err != nil || id != "colors" || dir != g.Dirs["colors"] {
		t.Errorf("resolve: %s %s %v", id, dir, err)
	}
	if _, _, err := im.Resolve("", "charts"); err == nil || !strings.Contains(err.Error(), "no dependency charts") {
		t.Errorf("an import of what isn't named: %v", err)
	}

	// A hash that isn't the files': nothing used.
	os.WriteFile(filepath.Join(app, "asuka.toml"), []byte("[dependencies]\ncolors = \""+line("v1.0.0", h2)+"\"\n"), 0o644)
	if _, err := LoadGraph(app); err == nil || !strings.Contains(err.Error(), "aren't the ones asuka.toml names") {
		t.Errorf("a wrong hash: %v", err)
	}

	// Two packages naming it at two versions: an error naming both,
	// until the app names one.
	a, b := t.TempDir(), t.TempDir()
	os.WriteFile(filepath.Join(a, "asuka.toml"), []byte("name = \"a\"\n[dependencies]\ncolors = \""+line("v1.0.0", h1)+"\"\n"), 0o644)
	os.WriteFile(filepath.Join(b, "asuka.toml"), []byte("name = \"b\"\n[dependencies]\ncolors = \""+line("v2.0.0", h2)+"\"\n"), 0o644)
	both := "name = \"app\"\n[dependencies]\na = \"" + filepath.ToSlash(a) + "\"\nb = \"" + filepath.ToSlash(b) + "\"\n"
	os.WriteFile(filepath.Join(app, "asuka.toml"), []byte(both), 0o644)
	if _, err := LoadGraph(app); err == nil || !strings.Contains(err.Error(), "colors is named at two versions") || !strings.Contains(err.Error(), "by a") || !strings.Contains(err.Error(), "by b") {
		t.Errorf("a conflict: %v", err)
	}
	os.WriteFile(filepath.Join(app, "asuka.toml"), []byte(both+"colors = \""+line("v2.0.0", h2)+"\"\n"), 0o644)
	g, err = LoadGraph(app)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(g.Dirs["colors"], "colors.asuka")); string(b) != "pub let red = 2\n" {
		t.Errorf("the app's choice: %q", b)
	}
	if len(g.Local) != 2 {
		t.Errorf("local: %v", g.Local)
	}
	// A dependency under another name than its own.
	os.WriteFile(filepath.Join(app, "asuka.toml"), []byte("[dependencies]\npalette = \""+line("v1.0.0", h1)+"\"\n"), 0o644)
	if _, err := LoadGraph(app); err == nil || !strings.Contains(err.Error(), "is named colors") {
		t.Errorf("another name: %v", err)
	}
}
