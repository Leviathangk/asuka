//go:build !darwin && !linux && !freebsd && !netbsd && !openbsd && !dragonfly && !windows

package progress

import "os"

// terminal: none on this system.
func terminal(f *os.File) bool { return false }

func terminalSize(f *os.File) (int, int) { return 0, 0 }
