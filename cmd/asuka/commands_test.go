package main

import (
	"strings"
	"testing"
)

// A command asuka doesn't have is answered with the one it's close to,
// or that another tool calls by that name, and only one it has.
func TestNearCommand(t *testing.T) {
	for name, want := range map[string]string{
		"bild": " (did you mean asuka build?)", "tset": " (did you mean asuka test?)", "init": " (did you mean asuka new?)",
		"start": " (did you mean asuka dev?)", "frobnicate": "",
	} {
		if got := nearCommand(name); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	for from, to := range otherCommands {
		if !strings.Contains(usageText, "\n  asuka "+to+" ") {
			t.Errorf("%s: there's no asuka %s", from, to)
		}
	}
}
