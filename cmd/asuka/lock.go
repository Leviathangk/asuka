package main

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/asuka/internal/progress"
)

// lockShared holds dir (a host's sources and build, shared by every app
// and every checkout of asuka on the machine) for one build at a time:
// another asuka building there (an app in another terminal, another
// worktree) waits, rather than writing its sources under this one's
// Gradle or swiftc. unlock lets the next one in; a process that dies
// lets go of it too.
func lockShared(dir string) (unlock func(), err error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	// Used now: the build cache evicts what was used least lately.
	now := time.Now()
	os.Chtimes(dir, now, now)
	f, err := os.OpenFile(filepath.Join(dir, ".asuka-lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	if ok, err := tryLockFile(f); err != nil {
		f.Close()
		return nil, err
	} else if !ok {
		fmt.Fprintf(progress.Stdout, "asuka: waiting for another build in %s\n", dir)
		start := time.Now()
		if err := lockFile(f); err != nil {
			f.Close()
			return nil, err
		}
		fmt.Fprintf(progress.Stdout, "asuka: waited %s\n", time.Since(start).Round(time.Second))
	}
	return func() {
		unlockFile(f)
		f.Close()
	}, nil
}
