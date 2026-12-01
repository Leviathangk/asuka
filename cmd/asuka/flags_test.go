package main

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestFlags(t *testing.T) {
	type got struct {
		platform, device string
		port             int
		once, verbose    bool
		args             []string
	}
	for _, c := range []struct {
		args []string
		want got
		err  string
	}{
		{[]string{"--target", "ios", "app"}, got{platform: "ios", args: []string{"app"}}, ""},
		{[]string{"--target=web", "--port=9000"}, got{platform: "web", port: 9000}, ""},
		{[]string{"-t", "android", "-d", "Pixel"}, got{platform: "android", device: "Pixel"}, ""},
		{[]string{"-tios", "-dPixel"}, got{platform: "ios", device: "Pixel"}, ""},
		{[]string{"-v", "--once"}, got{once: true, verbose: true}, ""},
		{[]string{"-vt", "ios"}, got{platform: "ios", verbose: true}, ""},
		{[]string{"-vtios"}, got{platform: "ios", verbose: true}, ""},
		{[]string{"app", "--once", "-t", "ios"}, got{platform: "ios", once: true, args: []string{"app"}}, ""},
		{[]string{"--once", "--", "-p", "--x"}, got{once: true, args: []string{"-p", "--x"}}, ""},
		{[]string{"-"}, got{args: []string{"-"}}, ""},
		{[]string{"--device", "-x"}, got{device: "-x"}, ""},
		{[]string{"-target", "ios"}, got{}, "-target: did you mean --target?"},
		{[]string{"-once"}, got{}, "-once: did you mean --once?"},
		{[]string{"--nope"}, got{}, "unknown flag --nope (asuka dev --help lists them)"},
		{[]string{"-x"}, got{}, "unknown flag -x"},
		{[]string{"--once=true"}, got{}, "--once takes no value"},
		{[]string{"--target"}, got{}, "--target needs a value"},
		{[]string{"-t"}, got{}, "-t needs a value"},
		{[]string{"-t", "mac2"}, got{}, `-t: --target mac2: one of`},
		{[]string{"--port", "x"}, got{}, `--port: "x" is not a whole number`},
	} {
		var o devOptions
		fs := devFlags(&o)
		err := fs.parse(c.args)
		if c.err != "" {
			if err == nil || !strings.Contains(err.Error(), c.err) {
				t.Errorf("%q: %v, want %q", c.args, err, c.err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%q: %v", c.args, err)
			continue
		}
		g := got{o.platform, o.device, o.port, o.once, o.verbose, fs.Args()}
		if g.platform != c.want.platform || g.device != c.want.device || g.port != c.want.port ||
			g.once != c.want.once || g.verbose != c.want.verbose || !slices.Equal(g.args, c.want.args) {
			t.Errorf("%q: %+v, want %+v", c.args, g, c.want)
		}
	}
}

func TestFlagsChanged(t *testing.T) {
	var o publishOptions
	fs := publishFlags(&o)
	if err := fs.parse([]string{"-t", "android", "--track", "internal"}); err != nil {
		t.Fatal(err)
	}
	if !fs.changed("target") || !fs.changed("track") || fs.changed("rollout") {
		t.Error(fs.set)
	}
	if o.track != "internal" || o.rollout != 0 {
		t.Error("defaults:", o.track, o.rollout)
	}
}

func TestFlagsHelp(t *testing.T) {
	var o buildOptions
	fs := buildFlags(&o)
	var b bytes.Buffer
	fs.out = &b
	for _, h := range []string{"-h", "--help"} {
		b.Reset()
		if err := fs.parse([]string{"--simulator", h}); !errors.Is(err, errHelp) {
			t.Fatal(h, err)
		}
		help := b.String()
		for _, want := range []string{
			"usage: asuka build [flags] [dir]\n",
			"\n  -t, --target <target>\n        the target to build for: ios,",
			"\n      --distribution <distribution>\n        iOS: app-store, ad-hoc or development (default: app-store)\n",
			"\n  -o, --out <directory>\n",
			"\n      --simulator\n",
			"\n  -v, --verbose\n        print the commands asuka runs\n",
		} {
			if !strings.Contains(help, want) {
				t.Errorf("%s: no %q in\n%s", h, want, help)
			}
		}
		for _, l := range strings.Split(help, "\n") {
			if len(l) > 80 {
				t.Errorf("%s: a line over 80 columns: %q", h, l)
			}
		}
	}
}

// Every command takes --quiet (-q where it's free), which draws no
// progress, wherever it's given.
func TestFlagsQuiet(t *testing.T) {
	for _, args := range [][]string{{"--quiet", "app"}, {"app", "-q"}, {"-vq"}} {
		fs := newFlagSet("run", "[dir]")
		var verbose bool
		fs.Bool(&verbose, "verbose", 'v', "")
		if err := fs.parse(args); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}
	fs := newFlagSet("x", "")
	var other bool
	fs.Bool(&other, "query", 'q', "")
	if err := fs.parse([]string{"-q", "--quiet"}); err != nil || !other {
		t.Fatalf("-q stays the command's own: %v %v", err, other)
	}
	var b bytes.Buffer
	fs.out = &b
	fs.parse([]string{"--help"})
	if !strings.Contains(b.String(), "\n      --quiet\n        draw no progress") {
		t.Errorf("help:\n%s", b.String())
	}
}
