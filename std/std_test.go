package std

import (
	"path/filepath"
	"testing"
)

// Origin names a package by the tree it's in, not by its directory's
// path: an installed CLI's copies are in its cache, under directories
// named for their hash, and a build that took platform/sqlite for a std
// package linked no SQLite.
func TestOrigin(t *testing.T) {
	for path, want := range map[string]string{"std/time": "std", "platform/sqlite": "sdk"} {
		d, ok := Package(path)
		if !ok {
			t.Fatalf("no %s", path)
		}
		kind, _, ok := Origin(d)
		if !ok || kind != want {
			t.Errorf("Origin(%s) = %q, %v; want %q", d, kind, ok, want)
		}
	}
	if _, _, ok := Origin(filepath.Join(t.TempDir(), "sdk", "sqlite")); ok {
		t.Error("a directory named sdk/sqlite outside the CLI's is one of its packages")
	}
}
