package cbuild

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/asuka/internal/ccache"
)

// RunnerUnit is asuka-run's own C beside the core's: the fake host
// (core/host/fake) and the runner (core/runner, its main), compiled as
// the core is. A release prebuilds it for the desktops the CLI runs on,
// so asuka run and asuka test compile nothing the first time.
func RunnerUnit(core string) Unit {
	var srcs []string
	for _, d := range []string{"host/fake", "runner"} {
		s, _ := filepath.Glob(filepath.Join(core, filepath.FromSlash(d), "*.c"))
		srcs = append(srcs, s...)
	}
	u := CoreUnit(core)
	return Unit{Name: "runner", Sources: srcs, Flags: u.Flags, Embedded: u.Embedded, Whole: true}
}

// runnerOfCore is asuka-run linked as a program is (ProgramExe): the
// core's and the runner's libraries for this computer (RunnerUnit), the
// CLI's prebuilt ones when it has them, else built once into the cache
// and shared with every build that links them; what's compiled is only
// what the build adds (an app compiled to C, its externs' C). The dev
// configuration's (o.Release: the release one's): the runner counts
// allocations and objects (ak_alloc_count), which a release's core
// doesn't. Without Extra or Foreign, the runner itself is cached.
func runnerOfCore(core string, o RunnerOptions) (string, error) {
	tc, err := ForTarget(Host())
	if err != nil {
		return "", err
	}
	debug := !o.Release
	f := o.Foreign
	var as []archiveRef
	for _, u := range []Unit{RunnerUnit(core), CoreUnit(core)} {
		p, err := tc.UnitArchive(u, debug)
		if err != nil {
			return "", err
		}
		as = append(as, archiveRef{p, u.Whole})
	}
	flags := tc.coreFlags(core, debug)
	objs, err := tc.linkSource(core, debug, len(o.Extra) > 0, f.glue(), f.libs(), o.Builtins)
	if err != nil {
		return "", err
	}
	ld := tc.consoleLink(false)
	name := "asuka-run"
	if Host().OS == "windows" {
		name += ".exe"
	}
	if len(o.Extra) == 0 && f == nil {
		key := []string{"c-runner-2", tc.CC.Identity(), tc.Target.String(), strings.Join(ld, "\x00")}
		for _, a := range as {
			st, err := os.Stat(a.path)
			if err != nil {
				return "", err
			}
			key = append(key, a.path, fmt.Sprint(st.Size(), st.ModTime().UnixNano()))
		}
		exe := filepath.Join(ccache.Sharded("c", "x", ccache.Key(append(key, Keys(objs)...)...), ""), name)
		if _, err := os.Stat(exe); err == nil {
			ccache.Touch(filepath.Dir(exe))
			return exe, nil
		}
		return exe, tc.link(Paths(objs), as, ld, exe)
	}
	if o.Dir == "" {
		return "", fmt.Errorf("cbuild: a runner with extra sources needs a directory of the caller's")
	}
	mine := append([]string{}, o.Extra...)
	if f.glue() {
		mine = append(mine, f.Glue)
	}
	more, err := tc.CC.CompileCached(mine, append(append(append([]string{}, flags...), linkDefines(len(o.Extra) > 0, f.glue(), f.libs(), o.Builtins)...), AppFlags(tc.CC, tc.Target)...))
	if err != nil {
		return "", err
	}
	paths := append(Paths(objs), Paths(more)...)
	if f != nil {
		units, err := f.objects(tc.CC, append([]string{"-I" + filepath.Join(core, "include")}, tc.base(debug)...))
		if err != nil {
			return "", err
		}
		paths = append(paths, units...)
		ld = append(ld, f.Link...)
		for _, u := range f.Libs {
			p, err := tc.UnitArchive(u, debug)
			if err != nil {
				return "", fmt.Errorf("cbuild: %s: %v", u.Name, err)
			}
			if p != "" {
				as = append(as, archiveRef{p, false})
			}
		}
	}
	exe := filepath.Join(o.Dir, name)
	return exe, tc.link(paths, as, ld, exe)
}
