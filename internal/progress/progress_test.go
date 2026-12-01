package progress

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// fake draws on a buffer, its terminal w columns and h rows, its clock
// t's; it's reset when the test ends.
func fake(t *testing.T, w, h int) (*bytes.Buffer, *time.Time) {
	t.Helper()
	var buf bytes.Buffer
	clock := time.Unix(1000, 0)
	mu.Lock()
	out, size, now, roots, drawn, partial, stdoutTerminal = &buf, func() (int, int) { return w, h }, func() time.Time { return clock }, nil, 0, false, false
	mu.Unlock()
	t.Cleanup(func() {
		mu.Lock()
		out, size, now, roots, drawn, partial, stdoutTerminal = nil, nil, time.Now, nil, 0, false, false
		mu.Unlock()
	})
	return &buf, &clock
}

func draw() {
	mu.Lock()
	drawLocked()
	mu.Unlock()
}

func TestTree(t *testing.T) {
	_, clock := fake(t, 80, 24)
	core := Start("compiling core (dev, darwin-arm64)", 412)
	core.Add(37)
	a := core.Start("vm/interp.c", 0)
	core.Start("ui/layout.c", 0)
	dl := StartBytes("fetching asuka-prebuilt-darwin-arm64-1.0.0.tar.gz", 8_000_000)
	dl.Add(3_100_000)
	if got := render(roots, *clock, 80, 24); len(got) != 0 {
		t.Fatalf("drawn before Delay: %q", got)
	}
	*clock = clock.Add(Delay)
	want := []string{
		"[37/412] compiling core (dev, darwin-arm64)",
		"├─ vm/interp.c",
		"└─ ui/layout.c",
		"[3.1 MB/8.0 MB] fetching asuka-prebuilt-darwin-arm64-1.0.0.tar.gz",
	}
	if got := render(roots, *clock, 80, 24); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("drawn:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	a.End()
	core.Add(1)
	want = []string{"[38/412] compiling core (dev, darwin-arm64)", "└─ ui/layout.c", want[3]}
	if got := render(roots, *clock, 80, 24); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("after an end:\n%s", strings.Join(got, "\n"))
	}
}

func TestCutToTerminal(t *testing.T) {
	_, clock := fake(t, 20, 4)
	n := Start("compiling a unit with a long name", 9)
	for _, f := range []string{"a.c", "b.c", "c.c", "d.c", "e.c"} {
		n.Start(f, 0)
	}
	*clock = clock.Add(Delay)
	got := render(roots, *clock, 20, 4)
	want := []string{"[0/9] compiling a …", "├─ a.c", "└─ … 4 more"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("drawn:\n%s", strings.Join(got, "\n"))
	}
	for _, l := range got {
		if len([]rune(l)) > 19 {
			t.Errorf("%q is wider than the terminal's last column", l)
		}
	}
}

func TestDrawAndErase(t *testing.T) {
	buf, clock := fake(t, 80, 24)
	n := Start("compiling core (dev, darwin-arm64)", 2)
	n.Start("vm/interp.c", 0)
	draw()
	if buf.Len() != 0 {
		t.Fatalf("drawn before Delay: %q", buf)
	}
	*clock = clock.Add(Delay)
	draw()
	if s := buf.String(); !strings.Contains(s, "[0/2] compiling core (dev, darwin-arm64)\n└─ vm/interp.c") || strings.HasSuffix(s, "\n") {
		t.Fatalf("first draw: %q", s)
	}
	buf.Reset()
	n.Add(1)
	draw()
	// Back up a line (two were drawn), clear, draw again.
	if s := buf.String(); !strings.Contains(s, "\r\x1b[1A\x1b[J[1/2]") {
		t.Fatalf("redraw: %q", s)
	}
	buf.Reset()
	n.End()
	if s := buf.String(); s != "\r\x1b[1A\x1b[J" {
		t.Fatalf("the last end erases what's drawn: %q", s)
	}
	buf.Reset()
	draw()
	if buf.Len() != 0 {
		t.Fatalf("drawn with no tasks: %q", buf)
	}
}

func TestNil(t *testing.T) {
	var n *Node
	n.Add(1)
	n.Reset()
	n.End()
	if c := n.Start("x", 0); c == nil {
		t.Fatal("a nil parent's child is a task of its own")
	} else {
		c.End()
	}
}

func TestStatus(t *testing.T) {
	_, clock := fake(t, 80, 24)
	g := Start("gradle :app:assembleDebug", 0)
	g.Add(12)
	g.Status(":app:compileDebugKotlin")
	*clock = clock.Add(Delay)
	want := "[12] gradle :app:assembleDebug\n└─ :app:compileDebugKotlin"
	if got := strings.Join(render(roots, *clock, 80, 24), "\n"); got != want {
		t.Fatalf("drawn:\n%s\nwant:\n%s", got, want)
	}
}

// What's written through Stdout and Stderr erases the tree first; a
// line written in part holds it back until the line ends.
func TestWriters(t *testing.T) {
	buf, clock := fake(t, 80, 24)
	f, err := os.CreateTemp(t.TempDir(), "stderr")
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stderr
	os.Stderr = f
	defer func() { os.Stderr = old }()
	n := Start("compiling core (dev, darwin-arm64)", 2)
	defer n.End()
	n.Start("vm/interp.c", 0)
	*clock = clock.Add(Delay)
	draw()
	buf.Reset()
	fmt.Fprint(Stderr, "asuka: a message\n")
	if s := buf.String(); s != "\r\x1b[1A\x1b[J" {
		t.Fatalf("erased before the message: %q", s)
	}
	buf.Reset()
	draw()
	if !strings.Contains(buf.String(), "[0/2] compiling core") {
		t.Fatalf("drawn again under it: %q", buf)
	}
	buf.Reset()
	fmt.Fprint(Stderr, "Continue? ")
	draw()
	if s := buf.String(); s != "\r\x1b[1A\x1b[J" {
		t.Fatalf("a line in part isn't drawn over: %q", s)
	}
	buf.Reset()
	fmt.Fprint(Stderr, "yes\n")
	draw()
	if !strings.Contains(buf.String(), "[0/2] compiling core") {
		t.Fatalf("drawn once the line ends: %q", buf)
	}
	b, _ := os.ReadFile(f.Name())
	if string(b) != "asuka: a message\nContinue? yes\n" {
		t.Errorf("what was written: %q", b)
	}
	// Standard output that isn't the terminal (a pipe) leaves the tree.
	buf.Reset()
	fmt.Fprint(Stdout, "")
	if buf.Len() != 0 {
		t.Errorf("standard output, a pipe: %q", buf)
	}
}
