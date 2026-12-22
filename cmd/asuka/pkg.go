package main

import (
	"archive/tar"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/egoist/asuka/internal/nativegen"
	"github.com/egoist/asuka/internal/pkgs"
	"github.com/egoist/asuka/internal/progress"
	"github.com/egoist/asuka/lang/compile"
	"github.com/egoist/asuka/lang/doc"
)

// Packages (rfcs/0019, docs/packages.md): a dependency is a repository
// at a version with its files' hash; publishing is pushing a tag. asuka
// add, remove, update and fetch; asuka pkg new, check and publish.

func cmdAdd(args []string) error {
	var dir string
	fs := newFlagSet("add", "<repository>[@version][/dir] | <directory>...")
	fs.about = "Adds packages to the project's asuka.toml, each under its name: a repository at a\n" +
		"version (its latest tag unless one is given; @latest/dir for a package in a\n" +
		"directory of it), with its files' hash, or a directory beside it (../colors).\n" +
		"It fetches each and says whether it's pure or a platform package, and why."
	fs.String(&dir, "dir", 'C', ".", "the project's directory")
	if err := fs.parse(args); err != nil {
		return err
	}
	if len(fs.Args()) == 0 {
		return errors.New("add: name the packages to add: a repository (https://github.com/acme/charts) or a directory (../charts)")
	}
	for _, a := range fs.Args() {
		name, spec, pkgDir, err := addSpec(a, dir)
		if err != nil {
			return fmt.Errorf("add: %v", err)
		}
		m, _ := pkgs.ReadManifest(dir)
		old := m.Dependencies[name]
		if err := pkgs.SetDependency(dir, name, spec); err != nil {
			return fmt.Errorf("add: %v", err)
		}
		if _, err := pkgs.LoadGraph(dir); err != nil {
			pkgs.SetDependency(dir, name, old) // as it was
			return fmt.Errorf("add: %v", err)
		}
		fmt.Fprintf(progress.Stdout, "added    %s = %q\n         %s\n", name, spec, classOf(pkgDir))
	}
	return nil
}

// addSpec reads what asuka add was given (a repository, maybe at a
// version and in a directory, maybe with its hash; or a directory) into
// the package's name, its line's spec, and its files' directory.
func addSpec(a, project string) (name, spec, dir string, err error) {
	if strings.HasPrefix(a, "std/") || strings.HasPrefix(a, "platform/") {
		return "", "", "", fmt.Errorf("%s: the standard library (std/) and the platform SDK (platform/) come with the asuka CLI: import it, nothing to add", a)
	}
	if strings.HasPrefix(a, ".") || strings.HasPrefix(a, "/") || filepath.IsAbs(a) {
		p := a
		if !filepath.IsAbs(p) {
			p = filepath.Join(project, p)
		}
		m, err := pkgs.ReadManifest(p)
		if err != nil {
			return "", "", "", err
		}
		if _, err := os.Stat(filepath.Join(p, pkgs.ManifestFile)); err != nil {
			return "", "", "", fmt.Errorf("%s: no %s: a package's directory has one", a, pkgs.ManifestFile)
		}
		if err := pkgs.CheckName(m.Name); err != nil {
			return "", "", "", fmt.Errorf("%s: its %s's name: %v", a, pkgs.ManifestFile, err)
		}
		return m.Name, filepath.ToSlash(a), p, nil
	}
	if !strings.Contains(a, "://") {
		a = "https://" + a // github.com/acme/charts
	}
	rest, hash, _ := strings.Cut(a, "#")
	repo, ref, sub := rest, "", ""
	if at := strings.LastIndex(rest, "@"); at > strings.Index(rest, "://")+3 {
		repo, ref = rest[:at], rest[at+1:]
		if r, s, ok := strings.Cut(ref, "/"); ok {
			ref, sub = r, strings.Trim(s, "/")
		}
	}
	repo = strings.TrimSuffix(strings.TrimSuffix(repo, "/"), ".git")
	if ref == "" || ref == "latest" {
		tags, err := pkgs.Tags(repo, sub)
		if err != nil {
			return "", "", "", err
		}
		if len(tags) == 0 {
			want := "v1.0.0"
			if sub != "" {
				want = sub + "/v1.0.0"
			}
			return "", "", "", fmt.Errorf("%s has no version tags (%s): name a tag or a commit with @", repo, want)
		}
		ref = pkgs.TagRef(tags[0], sub)
	}
	d := pkgs.Dep{Key: "x", Repo: repo, Ref: ref, Sub: sub, Hash: hash}
	tmp, got, err := pkgs.Download(d)
	if err != nil {
		return "", "", "", err
	}
	defer os.RemoveAll(tmp)
	if hash != "" && got != hash {
		return "", "", "", fmt.Errorf("%s's files aren't the ones the line names (%s, not %s): the tag moved or the download changed; nothing from it is used", d.Where(), got, hash)
	}
	d.Hash = got
	m, err := pkgs.ReadManifest(tmp)
	if err != nil {
		return "", "", "", err
	}
	if err := pkgs.CheckName(m.Name); err != nil {
		return "", "", "", fmt.Errorf("%s: its %s's name: %v", d.Where(), pkgs.ManifestFile, err)
	}
	kept, err := pkgs.Keep(tmp, got)
	if err != nil {
		return "", "", "", err
	}
	d.Key = m.Name
	return m.Name, d.String(), kept, nil
}

// classOf says what the package in dir is: pure, or a platform package
// and why.
func classOf(dir string) string {
	res, err := compile.Dir(dir, &compile.Options{CheckOnly: true, NoCatalogs: true})
	if err != nil {
		return "(not classified: " + err.Error() + ")"
	}
	if res.Program == nil || res.Program.Root == nil {
		return "(not classified: it doesn't compile)"
	}
	return compile.Classify(res.Program, res.Fset)[res.Program.Root].String()
}

func cmdRemove(args []string) error {
	var dir string
	fs := newFlagSet("remove", "<name>...")
	fs.about = "Removes dependencies from the project's asuka.toml."
	fs.String(&dir, "dir", 'C', ".", "the project's directory")
	if err := fs.parse(args); err != nil {
		return err
	}
	if len(fs.Args()) == 0 {
		return errors.New("remove: name the dependencies to remove")
	}
	m, err := pkgs.ReadManifest(dir)
	if err != nil {
		return err
	}
	for _, name := range fs.Args() {
		if _, ok := m.Dependencies[name]; !ok {
			return fmt.Errorf("remove: %s isn't a dependency", name)
		}
		if err := pkgs.SetDependency(dir, name, ""); err != nil {
			return err
		}
		fmt.Fprintf(progress.Stdout, "removed  %s\n", name)
	}
	return nil
}

// cmdDepsUpdate is asuka update [names]: the dependencies' newer tags,
// written with --yes.
func cmdDepsUpdate(args []string) error {
	var dir string
	var yes bool
	fs := newFlagSet("update", "[name...]")
	fs.about = "Lists the newer tags of the dependencies' repositories (each, or those named), and\n" +
		"with --yes writes the latest: fetched, hashed, and said whether it's pure or a\n" +
		"platform package where that changed. (asuka update keygen makes the key that signs\n" +
		"a desktop app's updates.)"
	fs.String(&dir, "dir", 'C', ".", "the project's directory")
	fs.Bool(&yes, "yes", 'y', "write the latest version of each")
	if err := fs.parse(args); err != nil {
		return err
	}
	m, err := pkgs.ReadManifest(dir)
	if err != nil {
		return err
	}
	names := fs.Args()
	if len(names) == 0 {
		for n := range m.Dependencies {
			names = append(names, n)
		}
		sort.Strings(names)
	}
	newer := 0
	for _, name := range names {
		spec, ok := m.Dependencies[name]
		if !ok {
			return fmt.Errorf("update: %s isn't a dependency", name)
		}
		d, err := pkgs.ParseDep(name, spec)
		if err != nil {
			return err
		}
		if d.Path != "" {
			continue
		}
		tags, err := pkgs.Tags(d.Repo, d.Sub)
		if err != nil {
			return err
		}
		var later []string
		cur, curErr := pkgs.ParseVersion(strings.TrimPrefix(d.Ref, "v"))
		for _, t := range tags {
			ref := pkgs.TagRef(t, d.Sub)
			v, err := pkgs.ParseVersion(strings.TrimPrefix(ref, "v"))
			if err != nil || curErr == nil && v.Compare(cur) <= 0 {
				continue
			}
			later = append(later, ref)
		}
		if len(later) == 0 {
			fmt.Fprintf(progress.Stdout, "%-12s %s: the latest\n", name, d.Ref)
			continue
		}
		newer++
		also := ""
		if len(later) > 1 {
			also = " (also " + strings.Join(later[1:], ", ") + ")"
		}
		fmt.Fprintf(progress.Stdout, "%-12s %s → %s%s\n", name, d.Ref, later[0], also)
		if !yes {
			continue
		}
		oldDir, err := pkgs.Fetch(d, dir)
		if err != nil {
			return err
		}
		before := classOf(oldDir)
		_, nspec, newDir, err := addSpec(d.Repo+"@"+later[0]+subPart(d.Sub), dir)
		if err != nil {
			return err
		}
		if err := pkgs.SetDependency(dir, name, nspec); err != nil {
			return err
		}
		if after := classOf(newDir); after != before {
			fmt.Fprintf(progress.Stdout, "             was %s; now %s\n", before, after)
		}
	}
	if newer > 0 && !yes {
		fmt.Fprintln(progress.Stdout, "asuka update --yes writes the latest of each")
	}
	if yes {
		if _, err := pkgs.LoadGraph(dir); err != nil {
			return err
		}
	}
	return nil
}

func subPart(sub string) string {
	if sub == "" {
		return ""
	}
	return "/" + sub
}

func cmdFetch(args []string) error {
	var dir string
	fs := newFlagSet("fetch", "")
	fs.about = "Fetches every dependency into the build cache, checked against its hash, ahead of a\n" +
		"build (CI); the other commands fetch what they need as they go."
	fs.String(&dir, "dir", 'C', ".", "the project's directory")
	if err := fs.parse(args); err != nil {
		return err
	}
	g, err := pkgs.LoadGraph(dir)
	if err != nil {
		return err
	}
	fmt.Fprintf(progress.Stdout, "asuka: %d packages, in %s\n", len(g.Dirs), pkgs.CacheDir())
	return nil
}

func cmdPkg(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: asuka pkg new|check|publish [dir]")
	}
	switch args[0] {
	case "new":
		return cmdPkgNew(args[1:])
	case "check":
		return cmdPkgCheck(args[1:])
	case "publish":
		return cmdPkgPublish(args[1:])
	}
	return fmt.Errorf("asuka pkg %s: new, check or publish", args[0])
}

func cmdPkgNew(args []string) error {
	fs := newFlagSet("pkg new", "<dir>")
	fs.about = "Makes a package: asuka.toml (its name, version 0.1.0), a file with a function and\n" +
		"its test, and AGENTS.md. Platform code is added with asuka platform generate."
	if err := fs.parse(args); err != nil {
		return err
	}
	if fs.Arg(0) == "" {
		return errors.New("usage: asuka pkg new <dir>")
	}
	return newPackage(fs.Arg(0))
}

func cmdPkgCheck(args []string) error {
	fs := newFlagSet("pkg check", "[dir]")
	fs.about = "Checks a package as asuka pkg publish does before it tags it: its asuka.toml (name,\n" +
		"version, description, license), no directory dependencies, it compiles for every\n" +
		"target, its tests pass, every pub declaration has its ///, a platform package's\n" +
		"generated glue is current. It says whether it's pure or a platform package, and why."
	if err := fs.parse(args); err != nil {
		return err
	}
	dir := "."
	if fs.Arg(0) != "" {
		dir = fs.Arg(0)
	}
	_, summary, err := checkPackage(dir)
	if err != nil {
		return err
	}
	fmt.Fprintln(progress.Stdout, "checked  "+summary)
	return nil
}

// checkPackage makes the package checks of asuka pkg publish; summary
// says what was checked: "charts 1.3.0: pure, its tests passed, every pub
// declaration documented".
func checkPackage(dir string) (*pkgs.Manifest, string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, "", err
	}
	m, err := pkgs.ReadManifest(abs)
	if err != nil {
		return nil, "", err
	}
	var problems []string
	if _, err := os.Stat(filepath.Join(abs, pkgs.ManifestFile)); err != nil {
		return nil, "", fmt.Errorf("%s has no %s: asuka pkg new makes a package", dir, pkgs.ManifestFile)
	}
	if err := pkgs.CheckName(m.Name); err != nil {
		problems = append(problems, "its name: "+err.Error())
	}
	if _, err := pkgs.ParseVersion(m.Version); err != nil {
		problems = append(problems, fmt.Sprintf("its version %q isn't one (1.2.0, 1.3.0-beta.1): the tag is v<version>", m.Version))
	}
	if strings.TrimSpace(m.Description) == "" {
		problems = append(problems, "no description in asuka.toml: what it's for, in a line")
	}
	if strings.TrimSpace(m.License) == "" {
		problems = append(problems, "no license in asuka.toml: an SPDX identifier (MIT, Apache-2.0)")
	}
	for name, spec := range m.Dependencies {
		if d, err := pkgs.ParseDep(name, spec); err == nil && d.Path != "" {
			problems = append(problems, fmt.Sprintf("%s is a directory (%s): a published package's dependencies are repositories at versions (asuka add)", name, d.Path))
		}
	}
	if len(problems) > 0 {
		return nil, "", fmt.Errorf("%s:\n  %s", m.Name, strings.Join(problems, "\n  "))
	}
	// Every target's files compile.
	all, err := compile.DirPlatforms(abs, &compile.Options{CheckOnly: true}, nil)
	if err != nil {
		return nil, "", err
	}
	if len(all.Diags) > 0 {
		for _, d := range all.Diags {
			fmt.Fprintln(progress.Stderr, d)
		}
		return nil, "", errReported
	}
	// Its platform glue is what its declarations make.
	if hasDirectives(abs) {
		if p, err := nativegen.LoadAsuka(abs); err == nil {
			if stale, err := nativegen.Stale(p); err == nil && len(stale) > 0 {
				return nil, "", fmt.Errorf("%s: its generated platform code is stale (%s): run asuka platform generate", m.Name, strings.Join(stale, ", "))
			}
		}
	}
	// Documented.
	if dp, err := doc.Load(abs, m.Name); err == nil {
		if missing := dp.Undocumented(); len(missing) > 0 {
			return nil, "", fmt.Errorf("%s: what's pub has its /// comment; these don't: %s", m.Name, strings.Join(missing, ", "))
		}
	}
	// Its tests pass.
	tested := "no tests"
	if hasTests(abs) {
		if err := cmdTest([]string{abs}); err != nil {
			return nil, "", err
		}
		tested = "its tests passed"
	}
	res, err := compile.Dir(abs, &compile.Options{CheckOnly: true, NoCatalogs: true})
	if err != nil {
		return nil, "", err
	}
	class := compile.Classify(res.Program, res.Fset)[res.Program.Root].String()
	return m, fmt.Sprintf("%s %s: %s, %s, every pub declaration documented", m.Name, m.Version, class, tested), nil
}

func hasTests(dir string) bool {
	files, _ := filepath.Glob(filepath.Join(dir, "*.asuka"))
	for _, f := range files {
		if b, err := os.ReadFile(f); err == nil && regexp.MustCompile(`(?m)^test "`).Match(b) {
			return true
		}
	}
	return false
}

func cmdPkgPublish(args []string) error {
	var remote string
	fs := newFlagSet("pkg publish", "[dir]")
	fs.about = "Publishes a package: checks it (asuka pkg check), then, its working tree clean, tags the\n" +
		"commit v<version> (<dir>/v<version> for a package in a directory of the repository),\n" +
		"pushes the tag, and prints the line to add it with. No archive, nothing uploaded."
	fs.String(&remote, "remote", 0, "origin", "the git `remote` to push the tag to")
	if err := fs.parse(args); err != nil {
		return err
	}
	dir := "."
	if fs.Arg(0) != "" {
		dir = fs.Arg(0)
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	git := func(args ...string) (string, error) {
		cmd := exec.Command("git", args...)
		cmd.Dir = abs
		out, err := cmd.Output()
		if err != nil {
			msg := ""
			var ee *exec.ExitError
			if errors.As(err, &ee) {
				msg = strings.TrimSpace(string(ee.Stderr))
			}
			return "", fmt.Errorf("git %s: %v %s", strings.Join(args, " "), err, msg)
		}
		return strings.TrimSpace(string(out)), nil
	}
	top, err := git("rev-parse", "--show-toplevel")
	if err != nil {
		return fmt.Errorf("publish: %s isn't in a git repository: a package is published by tagging its repository", dir)
	}
	top, _ = filepath.EvalSymlinks(top)
	real, _ := filepath.EvalSymlinks(abs)
	rel, err := filepath.Rel(top, real)
	if err != nil {
		return err
	}
	rel = filepath.ToSlash(rel)
	if rel == "." {
		rel = ""
	}
	m, summary, err := checkPackage(abs)
	if err != nil {
		return err
	}
	fmt.Fprintln(progress.Stdout, "checked  "+summary)
	if dirty, err := git("status", "--porcelain", "--", "."); err != nil {
		return err
	} else if dirty != "" {
		return fmt.Errorf("publish: the working tree has changes (git status): commit them first, so the tag names what was checked")
	}
	tag := "v" + m.Version
	if rel != "" {
		tag = rel + "/" + tag
	}
	if _, err := git("rev-parse", "-q", "--verify", "refs/tags/"+tag); err == nil {
		return fmt.Errorf("publish: %s is tagged already: what a tag names never changes; raise the version in asuka.toml", tag)
	}
	if out, err := git("ls-remote", "--tags", remote, "refs/tags/"+tag); err == nil && out != "" {
		return fmt.Errorf("publish: %s has %s already: raise the version in asuka.toml", remote, tag)
	}
	url, err := git("remote", "get-url", remote)
	if err != nil {
		return err
	}
	head, _ := git("rev-parse", "--short", "HEAD")
	// With a message: git signs the tag where its config says to
	// (tag.gpgSign), and refuses to sign one without.
	if _, err := git("tag", "-m", m.Name+" "+m.Version, tag); err != nil {
		return err
	}
	if _, err := git("push", remote, "refs/tags/"+tag); err != nil {
		git("tag", "-d", tag)
		return err
	}
	fmt.Fprintf(progress.Stdout, "tagged   %s (%s), pushed to %s\n", tag, head, remote)
	// The files' hash, of what the tag names (as a fetch sees them: not
	// what git ignores in the working tree).
	hash, err := tagHash(abs, tag, rel)
	if err != nil {
		return err
	}
	repo := remoteHTTPS(url)
	fmt.Fprintf(progress.Stdout, "add it with:\n  asuka add %s@v%s%s#%s\n", repo, m.Version, subPart(rel), hash)
	return nil
}

// tagHash is the hash of the package's files at tag (its directory rel
// of the repository), from git archive's tar of them.
func tagHash(dir, tag, rel string) (string, error) {
	args := []string{"archive", "--format=tar", "--prefix=p/", tag}
	if rel != "" {
		args = append(args, rel)
	}
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git archive %s: %v", tag, err)
	}
	tmp, err := os.MkdirTemp("", "asuka-tag-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	tr := tar.NewReader(bytes.NewReader(out))
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", err
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		name := strings.TrimPrefix(path.Clean(h.Name), "p/")
		if rel != "" {
			name = strings.TrimPrefix(name, rel+"/")
		}
		p := filepath.Join(tmp, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(p), 0o755)
		b, err := io.ReadAll(tr)
		if err != nil {
			return "", err
		}
		if err := os.WriteFile(p, b, 0o644); err != nil {
			return "", err
		}
	}
	return pkgs.HashDir(tmp)
}

// remoteHTTPS is a remote's URL as a dependency names it: git@github.com:
// acme/charts.git is https://github.com/acme/charts.
func remoteHTTPS(u string) string {
	if strings.HasPrefix(u, "git@") {
		host, p, _ := strings.Cut(strings.TrimPrefix(u, "git@"), ":")
		u = "https://" + host + "/" + p
	}
	u = strings.TrimPrefix(u, "ssh://git@")
	if !strings.Contains(u, "://") {
		u = "https://" + u
	}
	return strings.TrimSuffix(strings.TrimSuffix(u, "/"), ".git")
}
