package appbuild

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/egoist/asuka/internal/cbuild"
	"github.com/egoist/asuka/internal/pkgs"
	"github.com/egoist/asuka/lang/bytecode"
	"github.com/egoist/asuka/platform/desktop"
	"github.com/egoist/asuka/std"
)

// Programs (docs/programs.md): a package whose fn main is its entry, a
// command-line tool. A project is one (asuka new --bin), or has some
// beside its app or library, each in a directory of its own named in
// asuka.toml:
//
//	[bin.notes]
//	path = "cli"
//
// or are built by another toolchain, a command the CLI runs for each
// target (a Go or Rust command-line tool the app ships):
//
//	[bin.notes-sync]
//	build = ["go", "build", "-o", "{out}", "./cmd/sync"]
//	env = { GOOS = "{goos}", GOARCH = "{goarch}", CGO_ENABLED = "0" }
//
//	[bin.notes-index]
//	build = ["cargo", "build", "--release", "--target", "{target}"]
//	output = "target/{target}/release/notes-index{exe}"

// Bin is one of a project's programs.
type Bin struct {
	Name string // the executable's
	Dir  string // its package's directory; "" for one Build makes
	// Build is the command that builds it, for a program another
	// toolchain builds; Env what it runs with. See Command.
	Build []string
	Env   map[string]string
	// Output is where Build leaves the program, relative to the
	// project, for a toolchain that picks its own place (cargo's
	// target/); "": Build writes it to {out}.
	Output string
}

// Built says whether the program is built by a command of its own,
// not compiled from Asuka.
func (b Bin) Built() bool { return len(b.Build) > 0 }

// Command is the program's build for t into out: its arguments and the
// environment over the CLI's. BuildVars' placeholders are replaced in
// the arguments and Env's values, and are in the environment too, for a
// script: ASUKA_OUT, ASUKA_OS, ASUKA_ARCH, ASUKA_EXE, ASUKA_TARGET,
// ASUKA_GOOS, ASUKA_GOARCH (Env's own over them).
func (b Bin) Command(t cbuild.Target, out string) (args, env []string) {
	vars := BuildVars(t, cbuild.Host())
	vars["{out}"] = out
	r := replacer(vars)
	for _, a := range b.Build {
		args = append(args, r.Replace(a))
	}
	for _, k := range []string{"{out}", "{os}", "{arch}", "{exe}", "{target}", "{goos}", "{goarch}"} {
		env = append(env, "ASUKA_"+strings.ToUpper(strings.Trim(k, "{}"))+"="+vars[k])
	}
	keys := make([]string, 0, len(b.Env))
	for k := range b.Env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		env = append(env, k+"="+r.Replace(b.Env[k]))
	}
	return args, env
}

// BuiltAt is where the build for t leaves the program: out, or Output
// (its placeholders replaced) in the project's directory dir.
func (b Bin) BuiltAt(t cbuild.Target, dir, out string) string {
	if b.Output == "" {
		return out
	}
	vars := BuildVars(t, cbuild.Host())
	vars["{out}"] = out
	return filepath.Join(dir, filepath.FromSlash(replacer(vars).Replace(b.Output)))
}

// BuildVars are the placeholders in a [bin]'s build, env and output, for
// target t built on host: each toolchain's names for it, none of them
// Asuka's internal ones ({out} besides, where the build writes the
// program).
//
//	{os}      macos, windows, linux ([c.prebuilt]'s names)
//	{arch}    arm64, x64
//	{exe}     .exe on Windows, else nothing
//	{target}  Rust's and clang's triple, the one Asuka's own toolchain
//	          for t would pick: on its own system, the system's
//	          (aarch64-apple-darwin, x86_64-pc-windows-msvc,
//	          x86_64-unknown-linux-gnu); cross-built, as Zig cross-builds
//	          (x86_64-pc-windows-gnu, MinGW, needing no Windows SDK;
//	          x86_64-unknown-linux-musl, static)
//	{goos}    Go's: darwin, windows, linux
//	{goarch}  Go's: arm64, amd64
func BuildVars(t, host cbuild.Target) map[string]string {
	name, arch, exe := t.OS, t.Arch, ""
	if name == "darwin" {
		name = "macos"
	}
	if arch == "amd64" {
		arch = "x64"
	}
	cpu := map[string]string{"arm64": "aarch64", "amd64": "x86_64", "386": "i686", "arm": "armv7"}[t.Arch]
	native := t.OS == host.OS
	var triple string
	switch t.OS {
	case "darwin":
		triple = cpu + "-apple-darwin"
	case "linux":
		triple = cpu + "-unknown-linux-gnu"
		if !native {
			triple = cpu + "-unknown-linux-musl"
		}
	case "windows":
		exe = ".exe"
		switch {
		case native:
			triple = cpu + "-pc-windows-msvc"
		case t.Arch == "arm64":
			triple = "aarch64-pc-windows-gnullvm" // Rust's MinGW on arm64
		default:
			triple = cpu + "-pc-windows-gnu"
		}
	}
	return map[string]string{"{os}": name, "{arch}": arch, "{exe}": exe, "{target}": triple, "{goos}": t.OS, "{goarch}": t.Arch}
}

func replacer(vars map[string]string) *strings.Replacer {
	pairs := make([]string, 0, 2*len(vars))
	for k, v := range vars {
		pairs = append(pairs, k, v)
	}
	return strings.NewReplacer(pairs...)
}

// bins reads a project's [bin] tables.
func bins(dir string, m *pkgs.Manifest) ([]Bin, error) {
	var out []Bin
	for name, b := range m.Bin {
		if !validBinName(name) {
			return nil, fmt.Errorf("asuka.toml: [bin.%s]: a program's name is letters, digits, - and _", name)
		}
		if len(b.Build) > 0 {
			if b.Path != "" {
				return nil, fmt.Errorf("asuka.toml: [bin.%s]: path or build, not both: path is an Asuka program's directory, build the command another toolchain builds one with", name)
			}
			if b.Output != "" && filepath.IsAbs(filepath.FromSlash(b.Output)) {
				return nil, fmt.Errorf("asuka.toml: [bin.%s]: output is relative to the project", name)
			}
			out = append(out, Bin{Name: name, Build: b.Build, Env: b.Env, Output: b.Output})
			continue
		}
		if len(b.Env) > 0 {
			return nil, fmt.Errorf("asuka.toml: [bin.%s]: env is for build's command", name)
		}
		if b.Output != "" {
			return nil, fmt.Errorf("asuka.toml: [bin.%s]: output is where build's command leaves the program", name)
		}
		if b.Path == "" {
			return nil, fmt.Errorf("asuka.toml: [bin.%s] needs path, its package's directory (path = \"cli\"), or build, the command that builds it (build = [\"go\", \"build\", \"-o\", \"{out}\", \".\"])", name)
		}
		if filepath.IsAbs(b.Path) {
			return nil, fmt.Errorf("asuka.toml: [bin.%s]: path is relative to the project", name)
		}
		d := filepath.Join(dir, filepath.FromSlash(b.Path))
		if d == dir {
			return nil, fmt.Errorf("asuka.toml: [bin.%s]: path is a directory of its own, not the project's (a project that's a program needs no [bin])", name)
		}
		out = append(out, Bin{Name: name, Dir: d})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func validBinName(s string) bool {
	if s == "" || s[0] == '-' || s[0] == '.' {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.') {
			return false
		}
	}
	return true
}

// binRoots maps a [bin] program's directory to its project's, which its
// compile resolves its dependencies and reads its catalogs through.
var binRoots sync.Map

func binRoot(dir string) string {
	if r, ok := binRoots.Load(filepath.Clean(dir)); ok {
		return r.(string)
	}
	return ""
}

// Bin is the project's program named name, as a project of its own: its
// directory, the project's dependencies.
func (p *Project) Bin(name string) (*Project, error) {
	for _, b := range p.Bins {
		if b.Name == name {
			if b.Built() {
				return nil, fmt.Errorf("[bin.%s] is built by its own command (asuka.toml's build): asuka run, test and build --bin take Asuka programs; asuka build puts it in the app", name)
			}
			if _, err := os.Stat(b.Dir); err != nil {
				return nil, fmt.Errorf("[bin.%s]: %v", name, err)
			}
			binRoots.Store(filepath.Clean(b.Dir), p.Dir)
			return &Project{Dir: b.Dir, Deps: p.Deps, Local: p.Local, Root: p.Dir}, nil
		}
	}
	if len(p.Bins) == 0 {
		return nil, fmt.Errorf("--bin %s: asuka.toml has no [bin] programs", name)
	}
	return nil, fmt.Errorf("--bin %s: asuka.toml's programs are %s", name, binNames(p.Bins))
}

func binNames(bs []Bin) string {
	var names []string
	for _, b := range bs {
		names = append(names, b.Name)
	}
	return strings.Join(names, ", ")
}

// ProgramName is the name a project's program runs as: its [bin]'s, or
// the project's (asuka.toml's name, else its directory's).
func (p *Project) ProgramName() string {
	if p.Root != "" {
		for _, b := range mustBins(p.Root) {
			if filepath.Clean(b.Dir) == filepath.Clean(p.Dir) {
				return b.Name
			}
		}
	}
	if p.File != "" {
		return strings.TrimSuffix(filepath.Base(p.File), ".asuka")
	}
	if m, err := pkgs.ReadManifest(p.Dir); err == nil && m.Name != "" {
		n := m.Name
		if i := strings.LastIndexByte(n, '/'); i >= 0 {
			n = n[i+1:]
		}
		return n
	}
	return filepath.Base(p.Dir)
}

func mustBins(dir string) []Bin {
	m, err := pkgs.ReadManifest(dir)
	if err != nil {
		return nil
	}
	b, _ := bins(dir, m)
	return b
}

// ProgramOptions say how a program runs on the VM (asuka run).
type ProgramOptions struct {
	Name           string   // what os.program() says
	Args           []string // os.args()
	Dir            string   // its working directory ("": this one)
	Trim           string   // what an error's trace names files relative to
	Env            []string // more of its environment (KEY=value)
	Stdin          io.Reader
	Stdout, Stderr io.Writer
}

// RunProgram runs m's fn main on the VM (asuka-run -main): the program
// with its arguments, its standard streams the given ones, its exit code
// returned. An error is the runner's own failure.
func RunProgram(m *bytecode.Module, o ProgramOptions) (int, error) {
	r, err := StartProgram(m, o)
	if err != nil {
		return 0, err
	}
	return r.Wait()
}

// A Run is a program running on the VM (StartProgram).
type Run struct {
	Cmd     *exec.Cmd
	cleanup func()
}

// Wait waits for it to end: its exit code. Meanwhile the signals are
// the program's: Ctrl-C reaches it from the terminal as it reaches this
// process (they're one process group), which waits for the program to
// end, its defers run (platform/os's signals); a terminate or a hangup sent
// to this process alone is passed on.
func (r *Run) Wait() (int, error) {
	defer r.cleanup()
	sigs := make(chan os.Signal, 4)
	signal.Notify(sigs, forwardedSignals...)
	defer func() {
		signal.Stop(sigs)
		close(sigs)
	}()
	go func() {
		for s := range sigs {
			if s != os.Interrupt && r.Cmd.Process != nil {
				r.Cmd.Process.Signal(s)
			}
		}
	}()
	err := r.Cmd.Wait()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() >= 0 {
		return exit.ExitCode(), nil
	}
	if err != nil {
		return 0, fmt.Errorf("asuka-run: %v", err)
	}
	return 0, nil
}

// StartProgram starts m's fn main on the VM, as RunProgram does, and
// returns as it runs.
func StartProgram(m *bytecode.Module, o ProgramOptions) (*Run, error) {
	if m.Main < 0 {
		return nil, errors.New("not a program: it has no fn main")
	}
	work, err := os.MkdirTemp("", "asuka-run-")
	if err != nil {
		return nil, err
	}
	exe, err := RunnerFor(m, work)
	if err != nil {
		os.RemoveAll(work)
		return nil, err
	}
	p, cleanup, err := writeModule(StripTests(m))
	if err != nil {
		os.RemoveAll(work)
		return nil, err
	}
	name := o.Name
	if name == "" {
		name = "main"
	}
	args := []string{"-main", "-program", name}
	if o.Trim != "" {
		args = append(args, "-trim", filepath.Clean(o.Trim))
	}
	args = append(append(args, p, "--"), o.Args...)
	cmd := exec.Command(exe, args...)
	cmd.Env = append(os.Environ(), o.Env...)
	cmd.Dir = o.Dir
	cmd.Stdin, cmd.Stdout, cmd.Stderr = o.Stdin, o.Stdout, o.Stderr
	if err := cmd.Start(); err != nil {
		cleanup()
		os.RemoveAll(work)
		return nil, err
	}
	return &Run{Cmd: cmd, cleanup: func() { cleanup(); os.RemoveAll(work) }}, nil
}

// ProgramBuild says how ProgramExe builds a program's executable.
type ProgramBuild struct {
	// Name and Version are the program's (a headless host's
	// asuka_desktop_app_name and _version).
	Name, Version string
	// Natives are the directories of the packages it uses with C for the
	// desktop (Windows, Linux): with any, it runs on the headless host.
	Natives []string
	Debug   bool
	// Root is what an error's trace names its files relative to (the
	// project's directory): not the build machine's paths.
	Root string
}

// ProgramExe builds a program's executable for t at out: the core with m
// compiled to C (its main), statically linked as far as the platform
// allows (Linux's musl, with Zig, when nothing it does needs the
// system's libraries loaded), and with the headless host
// (platform/desktop/program) when its packages have C for Windows or
// Linux. linked says how a Linux executable that isn't static is linked,
// and why (ProgramLinked); "" for one that is, and for the others'.
func ProgramExe(t cbuild.Target, m *bytecode.Module, o ProgramBuild, out string) (linked string, err error) {
	core, err := cbuild.CoreDir()
	if err != nil {
		return "", err
	}
	s := StripTests(m)
	if o.Root != "" {
		s.Funcs = slices.Clone(s.Funcs)
		for i := range s.Funcs {
			if r, err := filepath.Rel(o.Root, s.Funcs[i].File); err == nil && filepath.IsLocal(r) {
				s.Funcs[i].File = filepath.ToSlash(r)
			}
		}
	}
	app, err := AppC(s)
	if err != nil {
		return "", err
	}
	ffi, err := Foreign(m.C, t)
	if err != nil {
		return "", err
	}
	po := cbuild.ProgramOptions{App: app, Foreign: ffi, Debug: o.Debug, Builtins: s.Builtins}
	if len(o.Natives) > 0 && t.OS != "darwin" {
		natives, err := DesktopNatives(t, o.Natives)
		if err != nil {
			return "", err
		}
		d, err := desktop.Dir()
		if err != nil {
			return "", err
		}
		po.Host = append(append([]string{}, natives.Sources...), desktop.Headless(d))
		po.Deps = natives.Deps
		po.HostFlags = append(append([]string{}, natives.Flags...),
			"-DASUKA_PROGRAM_NAME="+cQuote(o.Name), "-DASUKA_PROGRAM_VERSION="+cQuote(o.Version))
		po.Link = natives.Libs
	}
	var tc *cbuild.Toolchain
	// Linked statically (musl) unless it needs the system's libraries:
	// the std packages' C (platform/sqlite's SQLite) is its own.
	var system []string // what loads the system's libraries
	for _, d := range o.Natives {
		system = append(system, packageName(d))
	}
	if ffi != nil && (ffi.Glue != "" || len(ffi.Units) > 0 || len(ffi.Link) > 0) {
		system = append(system, "its C")
	}
	if t.OS == "linux" && len(system) == 0 {
		if z, err := cbuild.Musl(t.Arch); err == nil {
			tc, po.Static = z, true
		}
	}
	if tc == nil {
		if tc, err = cbuild.ForTarget(t); err != nil {
			return "", err
		}
	}
	if t.OS == "linux" && !po.Static {
		linked = ProgramLinked(tc.CC.IsZig(), system)
	}
	return linked, tc.ProgramExe(core, po, out)
}

// ProgramLinked is what asuka build says of a Linux program's executable
// that isn't static: linked with glibc, the system's (zig: the one Zig
// builds against, cbuild.LinuxGlibc, or later), as what loads the
// system's libraries needs (system: its packages, "its C"), else because
// there's no Zig, which a static build needs. A static glibc isn't
// built: name and user lookups (getaddrinfo, getpwuid_r) load the
// system's NSS modules of the same glibc anyway, so it wouldn't stand
// alone; musl does them itself.
func ProgramLinked(zig bool, system []string) string {
	libc := "this system's glibc"
	if zig {
		libc = "glibc " + cbuild.LinuxGlibc + " or later"
	}
	if len(system) > 0 {
		return "linked with " + libc + ", for the system's libraries (" + strings.Join(system, ", ") + ")"
	}
	return "linked with " + libc + "; install Zig for a static executable that runs on any Linux"
}

// packageName is a package's import path from its directory: a std or
// sdk package's (platform/http), else its directory's name.
func packageName(dir string) string {
	switch kind, _, _ := std.Origin(dir); kind {
	case "std":
		return std.Prefix + filepath.Base(dir)
	case "sdk":
		return std.PlatformPrefix + filepath.Base(dir)
	}
	return filepath.Base(dir)
}

// cQuote is s as a C string literal, for a -D flag.
func cQuote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, c := range []byte(s) {
		switch {
		case c == '"' || c == '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		case c < 0x20 || c >= 0x7f:
			fmt.Fprintf(&b, "\\%03o", c)
		default:
			b.WriteByte(c)
		}
	}
	b.WriteByte('"')
	return b.String()
}
