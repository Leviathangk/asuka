package compile

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/asuka/internal/cachedir"
	"github.com/egoist/asuka/internal/progress"
	"github.com/egoist/asuka/lang/check"
	"github.com/egoist/asuka/lang/diag"
	"github.com/egoist/asuka/lang/ir"
	"github.com/egoist/asuka/lang/syntax"
)

// Values made at build time (rfcs/0018): a file's lets whose initializers
// are pure, computed by the VM runner as the program is built (lang/ir's
// consts.go lowers the module that makes them), put in the program as
// constants. A throw is a compile error where the let is written
// (constant-throws).

// BuildTime makes a compile compute the values it can at build time.
type BuildTime struct {
	// Runner is asuka-run's path, built once (Runner): an error leaves
	// every value to be made as the program starts, and is noted once.
	Runner func() (string, error)
	// Cache is a directory that keeps what a module of lets made, by its
	// hash, so a build that changed none of them runs nothing ("": none).
	Cache string
	// Timeout is how long the runner may take (0: 2 seconds); a let not
	// made by then is made as the program starts.
	Timeout time.Duration
	// Note hears why nothing was made at build time (no C compiler to
	// build the runner): once per BuildTime.
	Note func(string)

	noted sync.Once
}

// DefaultBuildTime is what asuka's commands use: the runner built for
// this computer, the user's cache.
func DefaultBuildTime() *BuildTime {
	bt := &BuildTime{Runner: func() (string, error) { return Runner(false) }, Cache: cachedir.Path("consts")}
	bt.Note = func(s string) { fmt.Fprintln(progress.Stderr, "asuka: "+s) }
	return bt
}

// maxConstBytes is the most a value made at build time may take in the
// program; a bigger one (a table of a million entries) is made as the
// program starts, so the program stays small.
const maxConstBytes = 1 << 20

// A constResult is the runner's line for a let.
type constResult struct {
	I      int    `json:"i"`
	V      string `json:"v"`
	Data   *bool  `json:"data"`
	Error  string `json:"error"`
	Trace  string `json:"trace"`
	Panic  bool   `json:"panic"`
	Impure bool   `json:"impure"`
}

// buildTimeValues computes prog's lets that may be made at build time:
// their values (hex, for ir.Options.Consts), and an error for each that
// threw.
func buildTimeValues(prog *check.Program, bt *BuildTime, opts *ir.Options) (map[*check.Global]string, []check.Diagnostic) {
	o := *opts
	o.ConstEval = true
	o.Locals, o.Cover, o.Preview, o.PreviewTests = false, nil, nil, false
	p, diags := ir.Lower(prog, &o)
	if len(diags) > 0 {
		return nil, nil // the program's own lowering reports them
	}
	lets := p.ConstLets()
	if len(lets) == 0 {
		return nil, nil
	}
	m := p.Encode().Encode()
	results, err := bt.run(m)
	if err != nil {
		bt.noted.Do(func() {
			if bt.Note != nil {
				bt.Note("values a program could make at build time are made as it starts: " + err.Error())
			}
		})
		return nil, nil
	}
	values := map[*check.Global]string{}
	var errs []check.Diagnostic
	for _, r := range results {
		if r.I < 0 || r.I >= len(lets) {
			continue
		}
		g := lets[r.I]
		switch {
		case r.Impure || r.Data != nil:
			// Made as the program starts.
		case r.Error != "":
			errs = append(errs, constantThrows(prog.Fset, g, r))
		case len(r.V) > 2*maxConstBytes:
			// Too big to carry in the program: made as it starts.
		case r.V != "":
			values[g] = r.V
		}
	}
	return values, errs
}

// constantThrows is the error for a let that threw as it was made: at
// its name, with the message and where in the code it was thrown.
func constantThrows(fset *syntax.FileSet, g *check.Global, r constResult) check.Diagnostic {
	var at syntax.Node = g.Decl
	if d, ok := g.Decl.(*syntax.LetDecl); ok && d.Pattern != nil {
		at = d.Pattern
	}
	rng := at.Range()
	pos, end := fset.Position(rng.Start), fset.Position(rng.End)
	where := ""
	// Its frames, innermost first, but the module's init (the let itself,
	// which the error is at).
	var frames []string
	for _, l := range strings.Split(strings.TrimSpace(r.Trace), "\n") {
		if l != "" && !strings.HasPrefix(l, "init (") {
			frames = append(frames, l)
		}
	}
	if len(frames) > 0 {
		where = " (in " + strings.Join(frames, ", called from ") + ")"
	}
	what := "throws"
	if r.Panic {
		what = "panics"
	}
	return check.NewDiagnostic(pos, end, diag.ConstantThrows, "%s is made at build time, and it %s: %s%s", g.Name(), what, r.Error, where)
}

// run runs the module of lets on the runner, or reads what a run of the
// same module kept.
func (bt *BuildTime) run(module []byte) ([]constResult, error) {
	runner, err := bt.Runner()
	if err != nil {
		return nil, err
	}
	h := sha256.New()
	h.Write(module)
	if st, err := os.Stat(runner); err == nil {
		fmt.Fprintf(h, "%s %d %d", runner, st.Size(), st.ModTime().UnixNano())
	}
	key := hex.EncodeToString(h.Sum(nil))
	var cached string
	if bt.Cache != "" {
		cached = filepath.Join(bt.Cache, key[:2], key+".jsonl")
		if b, err := os.ReadFile(cached); err == nil {
			return parseConstResults(b), nil
		}
	}
	dir, err := os.MkdirTemp("", "asuka-consts")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "consts.akb")
	if err := os.WriteFile(path, module, 0o644); err != nil {
		return nil, err
	}
	timeout := bt.Timeout
	if timeout == 0 {
		timeout = 2 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, runner, "-consts", "-no-diag", path)
	cmd.Env = runnerEnv(nil)
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	runErr := cmd.Run()
	results := parseConstResults(out.Bytes())
	if runErr != nil && ctx.Err() == nil {
		// It stopped on its own: what it finished stands, the rest is made
		// as the program starts. Kept: the same module stops the same way.
		var ee *exec.ExitError
		if !errors.As(runErr, &ee) {
			return nil, runErr
		}
	}
	if cached != "" && ctx.Err() == nil {
		// A run that took too long isn't kept: a less loaded computer may
		// finish it.
		if os.MkdirAll(filepath.Dir(cached), 0o755) == nil {
			tmp := cached + ".tmp" + fmt.Sprint(os.Getpid())
			if os.WriteFile(tmp, out.Bytes(), 0o644) == nil {
				os.Rename(tmp, cached)
			}
		}
	}
	return results, nil
}

func parseConstResults(b []byte) []constResult {
	var out []constResult
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 64<<10), 1<<30)
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 || line[0] != '{' {
			continue
		}
		var r constResult
		if json.Unmarshal(line, &r) == nil {
			out = append(out, r)
		}
	}
	return out
}
