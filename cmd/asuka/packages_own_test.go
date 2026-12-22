package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/egoist/asuka/std"
)

// ownTests are the directories of the CLI's packages and of the
// examples: every one with an asuka.toml.
func ownTests(t *testing.T) []string {
	t.Helper()
	dirs, err := std.PackageDirs()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"../../examples/*/asuka.toml", "../../examples/*/*/asuka.toml"} {
		ms, err := filepath.Glob(p)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range ms {
			if d := filepath.Dir(m); filepath.Base(d) != "dist" {
				dirs = append(dirs, d)
			}
		}
	}
	if len(dirs) < 100 {
		t.Fatalf("%d packages and examples", len(dirs))
	}
	return dirs
}

// Every package's and example's own test blocks pass as asuka test runs
// them, its results kept: what each test reads is said as it's read
// (core/runner/inputs.c), which a run that keeps nothing skips.
func TestOwnTests(t *testing.T) {
	t.Setenv("ASUKA_TEST_CACHE", t.TempDir())
	for _, d := range ownTests(t) {
		t.Run(filepath.Base(filepath.Dir(d))+"/"+filepath.Base(d), func(t *testing.T) {
			if out, err := asukaTest(t, d); err != nil {
				t.Errorf("%v\n%s", err, out)
			}
		})
	}
}

// A time a platform package makes of an instant says its zone: UTC,
// std/time's default, shows an app its events and files at the wrong
// hour, and every test, whose device is in UTC, passes.
func TestPlatformTimesSayTheirZone(t *testing.T) {
	made := regexp.MustCompile(`(^|[^.\w])time\.unix(Milli|Nano)?\(`)
	// The fakes' own clocks, constants; and what needs no zone.
	ok := regexp.MustCompile(`time\.unix(Milli|Nano)?\((0|1_700_000_000_000_000_000|t|occurrenceMs\(e\))\)`)
	ms, err := filepath.Glob("../../sdk/*/*.asuka")
	if err != nil || len(ms) == 0 {
		t.Fatal(err, len(ms))
	}
	for _, m := range ms {
		if strings.HasSuffix(m, "_test.asuka") {
			continue
		}
		b, err := os.ReadFile(m)
		if err != nil {
			t.Fatal(err)
		}
		for i, l := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(strings.TrimSpace(l), "//") {
				continue
			}
			l = ok.ReplaceAllString(l, "")
			if n := len(made.FindAllString(l, -1)); n > strings.Count(l, "zone: ") {
				t.Errorf("%s:%d: a time without its zone (clock.zone(), or .utc):\n%s", m, i+1, l)
			}
		}
	}
}
