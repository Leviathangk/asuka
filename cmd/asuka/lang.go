package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/egoist/asuka/internal/appbuild"
	"github.com/egoist/asuka/internal/progress"
	"github.com/egoist/asuka/lang/compile"
	"github.com/egoist/asuka/lang/diag"
	"github.com/egoist/asuka/lang/target"
)

// The commands of the Asuka language's compiler (lang/compile): check,
// test, run.

// errReported says the command printed what went wrong already.
var errReported = errors.New("failed")

// cmdCheck reports a package's diagnostics: for every platform's files
// (a package's tray_linux.asuka is Linux's), or --target's.
func cmdCheck(args []string) error {
	var platform string
	fs := newFlagSet("check", "[dir]")
	fs.about = "Checks the Asuka package in dir (default .): its files, and what they import, for every\n" +
		"target (the files for some targets only, tray_linux.asuka, with those of each). Prints\n" +
		"each problem as file:line:col: error[code]: message, then its help and its page (asuka\n" +
		"explain code prints the page), and which targets it's on when not every one."
	targetFlag(fs, &platform, []string{platformIOS, platformAndroid, platformMac, platformWindows, platformLinux, platformWeb},
		"check for this `target` only: ios, android, mac, windows, linux or web (default: every one)")
	fs.Bool(&jsonOut, "json", 0, "write each diagnostic as JSON, one object per line on stdout: code, severity, file, range, message, help, url (and targets, when not every one's)")
	variantFlags(fs)
	if err := fs.parse(args); err != nil {
		return err
	}
	if err := useVariant(); err != nil {
		return err
	}
	dir := "."
	if len(fs.Args()) > 0 {
		dir = fs.Args()[0]
	}
	var ps []target.Platform
	if platform != "" {
		ps = []target.Platform{langPlatform(platform)}
	}
	res, err := compile.DirPlatforms(dir, &compile.Options{Variant: appbuild.Variant, Defines: appbuild.Defines, BuildTime: appbuild.BuildTime()}, ps)
	if err != nil {
		return err
	}
	w := progress.Stderr
	if jsonOut {
		w = progress.Stdout
	}
	if printPlatformDiags(w, res, jsonOut) {
		return errReported
	}
	return nil
}

// printPlatformDiags prints a check's diagnostics for several platforms,
// paths relative to the working directory, as the terminal says them or
// as JSON lines; it reports whether there were errors.
func printPlatformDiags(w io.Writer, res *compile.Platforms, asJSON bool) bool {
	wd, _ := os.Getwd()
	print := func(d compile.PlatformDiagnostic, sev diag.Severity) {
		d.Diagnostic = relDiag(wd, d.Diagnostic)
		if asJSON {
			r := d.Record(sev)
			for _, p := range d.Platforms {
				r.Targets = append(r.Targets, string(p))
			}
			fmt.Fprintln(w, r.JSON())
			return
		}
		after := ""
		if d.Platforms != nil {
			after = "(for " + target.List(d.Platforms) + ")"
		}
		fmt.Fprintln(w, d.Format(sev, after))
	}
	for _, d := range res.Warnings {
		print(d, diag.Warning)
	}
	for _, d := range res.Diags {
		print(d, d.Severity())
	}
	return len(res.Diags) > 0
}

// runModule runs a compiled module's tests and prints what they print.
// hide is a test whose "ok" line isn't shown (main's).
func runModule(res *compile.Result, test bool, pattern string, verbose bool, hide string) error {
	runner, err := compile.Runner(false)
	if err != nil {
		return err
	}
	out, err := compile.Run(runner, res.Module, test, pattern)
	failed := false
	for _, line := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		switch {
		case line == "ok "+hide && hide != "":
		case strings.HasPrefix(line, "ok "):
			if verbose {
				fmt.Fprintln(progress.Stdout, line)
			}
		case strings.HasPrefix(line, "FAIL "):
			failed = true
			fmt.Fprintln(progress.Stdout, line)
		case line != "":
			fmt.Fprintln(progress.Stdout, line)
		}
	}
	if err != nil || failed {
		if !failed {
			return fmt.Errorf("the runner failed: %v", err)
		}
		return errReported
	}
	if !verbose && hide == "" {
		fmt.Fprintf(progress.Stdout, "ok (%d tests)\n", countTests(res, pattern))
	}
	return nil
}

func countTests(res *compile.Result, pattern string) int {
	n := 0
	for _, t := range res.Module.Tests {
		if pattern == "" || strings.Contains(t.Name, pattern) {
			n++
		}
	}
	return n
}
