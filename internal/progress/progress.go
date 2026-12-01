// Package progress shows what the CLI is doing while it works without
// saying anything else, as zig build does: a tree of tasks (compiling the
// core, a file of it in flight, a download) drawn on a terminal's
// standard error, redrawn as they advance and erased when the last one
// ends, so nothing of it stays in the terminal. Work that ends before
// Delay is never drawn; where standard error isn't a terminal (a pipe, a
// log, an editor's language server), nothing is.
//
// A task is a Node: Start makes one (a child of another's with
// Node.Start), Add advances it toward its total, End removes it and its
// children. Every Node method is safe on nil, so code that may or may not
// have a parent passes nil through.
package progress

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"
)

// Delay is how long a task runs before it's drawn; Refresh is how often
// the tree is drawn again.
const (
	Delay   = 500 * time.Millisecond
	Refresh = 80 * time.Millisecond
)

// A Node is a task, drawn as a line: its count ([done/total], or bytes),
// then its name, its children below it.
type Node struct {
	name     string
	status   string // what it's on now, drawn as a child's line
	done     int64
	total    int64
	bytes    bool
	started  time.Time
	parent   *Node
	children []*Node
	ended    bool
}

var (
	mu    sync.Mutex
	roots []*Node
	out   io.Writer // nil: nothing is drawn
	size  func() (width, height int)
	drawn int  // the lines drawn now
	ticks bool // the redrawing goroutine runs
	// partial: what was written last ended within a line, which a draw
	// would erase; stdoutTerminal: standard output is the terminal too.
	partial, stdoutTerminal bool
	now                     = time.Now
)

// Enable draws tasks on f when it's a terminal that takes escape
// sequences (not TERM=dumb; a Windows console's virtual terminal turned
// on), and reports whether it will.
func Enable(f *os.File) bool {
	if os.Getenv("TERM") == "dumb" || !terminal(f) {
		return false
	}
	mu.Lock()
	defer mu.Unlock()
	out = f
	size = func() (int, int) { return terminalSize(f) }
	stdoutTerminal = terminal(os.Stdout)
	return true
}

// Disable draws nothing more (asuka's --quiet), erasing what's drawn.
func Disable() {
	mu.Lock()
	defer mu.Unlock()
	clearLocked()
	out = nil
}

// Start starts a task at the top of the tree: total steps (0: none
// counted, only its name).
func Start(name string, total int64) *Node { return start(nil, name, total, false) }

// StartBytes starts a task of total bytes (a download), drawn in MB.
func StartBytes(name string, total int64) *Node { return start(nil, name, total, true) }

// Start starts a task under n: total steps (0: none counted).
func (n *Node) Start(name string, total int64) *Node { return start(n, name, total, false) }

func start(parent *Node, name string, total int64, bytes bool) *Node {
	c := &Node{name: name, total: total, bytes: bytes, parent: parent, started: now()}
	mu.Lock()
	defer mu.Unlock()
	if parent != nil && !parent.ended {
		parent.children = append(parent.children, c)
	} else {
		c.parent = nil
		roots = append(roots, c)
	}
	if out != nil && !ticks {
		ticks = true
		go tick()
	}
	return c
}

// Add advances n by d.
func (n *Node) Add(d int64) {
	if n == nil {
		return
	}
	mu.Lock()
	n.done += d
	mu.Unlock()
}

// Status says what n is on now (a tool's step), drawn under it; ""
// says nothing.
func (n *Node) Status(s string) {
	if n == nil {
		return
	}
	mu.Lock()
	n.status = s
	mu.Unlock()
}

// Reset counts n from 0 again (a download tried again).
func (n *Node) Reset() {
	if n == nil {
		return
	}
	mu.Lock()
	n.done = 0
	mu.Unlock()
}

// End removes n and its children from the tree; the last task's end
// erases what's drawn at once, before whatever the CLI says next.
func (n *Node) End() {
	if n == nil {
		return
	}
	mu.Lock()
	defer mu.Unlock()
	if n.ended {
		return
	}
	n.ended = true
	if n.parent != nil {
		n.parent.children = remove(n.parent.children, n)
	} else {
		roots = remove(roots, n)
	}
	if len(roots) == 0 {
		clearLocked()
	}
}

func remove(ns []*Node, n *Node) []*Node {
	for i, c := range ns {
		if c == n {
			return append(ns[:i:i], ns[i+1:]...)
		}
	}
	return ns
}

// Stdout and Stderr write to the process's standard output and error
// (os.Stdout's and os.Stderr's at the time) without breaking the tree:
// it's erased first, and drawn again under what's written. Everything
// the CLI says goes through them, as zig's output takes its progress's
// lock. A line written in part (a question, its answer to come) holds
// the tree back until it ends.
var (
	Stdout io.Writer = writer{}
	Stderr io.Writer = writer{stderr: true}
)

type writer struct{ stderr bool }

func (w writer) Write(b []byte) (int, error) {
	f := os.Stdout
	if w.stderr {
		f = os.Stderr
	}
	mu.Lock()
	defer mu.Unlock()
	if out != nil && (w.stderr || stdoutTerminal) {
		clearLocked()
		if len(b) > 0 {
			partial = b[len(b)-1] != '\n'
		}
	}
	return f.Write(b)
}

// Printf writes a message to standard error, as Stderr does.
func Printf(format string, args ...any) { fmt.Fprintf(Stderr, format, args...) }

// tick draws the tree every Refresh while there's one, and stops when
// it's empty (the next task starts it again).
func tick() {
	for {
		time.Sleep(Refresh)
		mu.Lock()
		if len(roots) == 0 || out == nil {
			ticks = false
			mu.Unlock()
			return
		}
		drawLocked()
		mu.Unlock()
	}
}

// drawLocked draws the tree over what's drawn.
func drawLocked() {
	if partial {
		return
	}
	w, h := size()
	lines := render(roots, now(), w, h)
	if len(lines) == 0 && drawn == 0 {
		return
	}
	var b strings.Builder
	b.WriteString("\x1b[?2026h") // synchronized: drawn at once, without tearing
	erase(&b)
	b.WriteString(strings.Join(lines, "\n"))
	b.WriteString("\x1b[?2026l")
	io.WriteString(out, b.String())
	drawn = len(lines)
}

// clearLocked erases what's drawn.
func clearLocked() {
	if out == nil || drawn == 0 {
		return
	}
	var b strings.Builder
	erase(&b)
	io.WriteString(out, b.String())
	drawn = 0
}

// erase moves to the first line drawn and clears to the screen's end:
// the cursor is left at the end of the last line drawn, on no newline.
func erase(b *strings.Builder) {
	b.WriteString("\r")
	if drawn > 1 {
		fmt.Fprintf(b, "\x1b[%dA", drawn-1)
	}
	b.WriteString("\x1b[J")
}

// render is the tree's lines at t, each cut to width (its last column
// left free, so a line never wraps) and at most height-1 of them: the
// tasks that have run Delay, their children whatever their age.
func render(roots []*Node, t time.Time, width, height int) []string {
	if width <= 0 {
		width = 80
	}
	if height <= 1 {
		height = 25
	}
	max := height - 1
	var lines []string
	var walk func(n *Node, prefix, branch string)
	walk = func(n *Node, prefix, branch string) {
		if len(lines) >= max {
			return
		}
		lines = append(lines, cut(prefix+branch+n.label(), width-1))
		child := prefix
		switch branch {
		case "├─ ":
			child += "│  "
		case "└─ ":
			child += "   "
		}
		kids := n.children
		if n.status != "" {
			kids = append(kids[:len(kids):len(kids)], &Node{name: n.status})
		}
		for i, c := range kids {
			if len(lines) >= max {
				return
			}
			if len(lines) == max-1 && i < len(kids)-1 {
				lines = append(lines, cut(fmt.Sprintf("%s└─ … %d more", child, len(kids)-i), width-1))
				return
			}
			b := "├─ "
			if i == len(kids)-1 {
				b = "└─ "
			}
			walk(c, child, b)
		}
	}
	for _, r := range roots {
		if t.Sub(r.started) >= Delay {
			walk(r, "", "")
		}
	}
	return lines
}

// label is a task's line: its count, then its name.
func (n *Node) label() string {
	switch {
	case n.bytes && n.total > 0:
		return fmt.Sprintf("[%s/%s] %s", mb(n.done), mb(n.total), n.name)
	case n.bytes:
		return fmt.Sprintf("[%s] %s", mb(n.done), n.name)
	case n.total > 0:
		return fmt.Sprintf("[%d/%d] %s", n.done, n.total, n.name)
	case n.done > 0:
		return fmt.Sprintf("[%d] %s", n.done, n.name)
	}
	return n.name
}

func mb(n int64) string { return fmt.Sprintf("%.1f MB", float64(n)/1e6) }

// cut is s in at most w columns (a rune each: the tree's lines are box
// drawing, a name's are ASCII, mostly).
func cut(s string, w int) string {
	if w < 1 {
		w = 1
	}
	r := []rune(s)
	if len(r) <= w {
		return s
	}
	if w == 1 {
		return "…"
	}
	return string(r[:w-1]) + "…"
}
