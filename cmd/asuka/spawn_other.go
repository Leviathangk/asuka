//go:build !darwin

package main

import (
	"errors"
	"os"
)

// spawnOwn is macOS's (see spawn_darwin.go).
func spawnOwn(path, dir string, env []string, stdout, stderr *os.File) (*os.Process, error) {
	return nil, errors.New("asuka: a process of its own is macOS's")
}
