package check

import (
	"fmt"

	"github.com/egoist/asuka/lang/diag"
	"github.com/egoist/asuka/lang/syntax"
)

// What runs on threads other than the main one, and what it can't reach
// there (rfcs/0020). The main thread's are state (a file's, a store's, a
// component's, a memo, a load), a file's var, views, the environment
// and the app's language, and the platform fns that aren't pure or
// anythread. spawn's block and a worker take values only, which their
// own checks keep them to; a server's handler given to http.serve with
// workers runs on each of the server's loops, and may hold closures:
// the closures it's made of are checked, through what they call, here.

// A mainUse is a function's own use of what's the main thread's: the
// first one, for the message.
type mainUse struct {
	native bool        // a platform fn of the main thread's: spawn's and workers' check too
	host   bool        // a platform interface's method given a callback: the host's, on the main thread
	at     syntax.Node // where
	what   string      // "reads count, which is state"
}

// noteHost notes, in the function being checked, a platform interface's
// method that takes a callback: the host calls it on the main thread.
func (c *Checker) noteHost(at syntax.Node, format string, args ...any) {
	if c.ctx != nil && c.ctx.main == nil {
		c.ctx.main = &mainUse{host: true, at: at, what: fmt.Sprintf(format, args...)}
	}
}

// noteMain notes, in the function being checked, a use of what's the
// main thread's.
func (c *Checker) noteMain(at syntax.Node, format string, args ...any) {
	if c.ctx != nil && c.ctx.main == nil {
		c.ctx.main = &mainUse{at: at, what: fmt.Sprintf(format, args...)}
	}
}

// A mainPath is how a function reaches what's the main thread's: its
// own use, or through a function it calls, or a closure it makes.
type mainPath struct {
	use     *mainUse
	via     *Function // the function it calls that reaches it; nil: its own, or a closure's
	closure *FuncCtx  // the closure it makes that does
	leaf    *Function // the function whose own use it is (a platform fn's: itself); nil: a closure's
}

// mainThreadOnly is which contexts reach what's the main thread's,
// themselves, through what they call or through a closure they make.
func (c *Checker) mainThreadOnly(ctxs []*FuncCtx) map[*FuncCtx]mainPath {
	t := map[*FuncCtx]mainPath{}
	for _, x := range ctxs {
		if x.main != nil {
			t[x] = mainPath{use: x.main, leaf: x.Func}
			continue
		}
		if x.peeksState {
			t[x] = mainPath{use: &mainUse{at: x.Node, what: "reads state under peek"}, leaf: x.Func}
			continue
		}
		for _, g := range append(x.globals, x.peekGlobals...) {
			if u := c.globalMain(g, x.Node); u != nil {
				t[x] = mainPath{use: u, leaf: x.Func}
				break
			}
		}
	}
	for changed := true; changed; {
		changed = false
		for _, x := range ctxs {
			p, ok := t[x]
			if !ok {
				for _, f := range append(x.calls, x.peekCalls...) {
					if f.Ctx == nil || f.Ctx == x {
						continue
					}
					if q, ok := t[f.Ctx]; ok {
						p = mainPath{use: q.use, via: f, leaf: q.leaf}
						t[x] = p
						ok = true
						changed = true
						break
					}
				}
				if !ok {
					continue
				}
			}
			if par := x.Parent; par != nil && x.IsClosure() {
				if _, done := t[par]; !done {
					t[par] = mainPath{use: p.use, closure: x, via: p.via, leaf: p.leaf}
					changed = true
				}
			}
		}
	}
	for x := range t {
		x.mainOnly = true
	}
	return t
}

// globalMain is what reading g means off the main thread: nil when it's
// a value any thread may read.
func (c *Checker) globalMain(g *Global, at syntax.Node) *mainUse {
	switch {
	case g.Kind == VarGlobal:
		return &mainUse{at: at, what: fmt.Sprintf("uses %s, a file's var", g.name)}
	case g.Kind == StateGlobal || g.Kind == MemoGlobal:
		return &mainUse{at: at, what: fmt.Sprintf("reads %s, which is state", g.name)}
	case !IsInvalid(g.Type) && !shareable(g.Type):
		return &mainUse{at: at, what: fmt.Sprintf("uses %s (%s), which is the main thread's", g.name, aType(g.Type))}
	}
	return nil
}

// shareable reports whether a value of t may be read by every loop of a
// server at once (made immortal, as constants are): values, closures
// (each checked where it's made), interfaces' values, platform objects
// (whose calls the main thread runs) and workers (whose queue any
// thread may call), not state, stores, views or tasks.
func shareable(t Type) bool { return shareable1(t, map[*TypeName]bool{}) }

func shareable1(t Type, seen map[*TypeName]bool) bool {
	switch x := t.(type) {
	case *Basic:
		return x != View && x != TestApp && x != Pointer
	case *Array:
		return shareable1(x.Elem, seen)
	case *Map:
		return shareable1(x.Elem, seen)
	case *Set:
		return shareable1(x.Elem, seen)
	case *Optional:
		return shareable1(x.Elem, seen)
	case *Tuple:
		for _, e := range x.Elems {
			if !shareable1(e, seen) {
				return false
			}
		}
		return true
	case *FuncType:
		return true
	case *Task, *Stream, *Seq, *Tree:
		return false
	case *TypeParam:
		return true
	case *Named:
		if seen[x.Obj] {
			return true
		}
		seen[x.Obj] = true
		s := x.Subst()
		switch x.Obj.Kind {
		case StructType:
			for _, f := range x.Obj.Fields {
				if !shareable1(s.Apply(f.Type), seen) {
					return false
				}
			}
			return true
		case EnumType:
			if x.Obj == loadingT {
				return false
			}
			for _, k := range x.Obj.Cases {
				for _, p := range k.Params {
					if !shareable1(s.Apply(p), seen) {
						return false
					}
				}
			}
			return true
		case InterfaceType, WorkerType:
			// A platform interface's object is a handle: its calls, from
			// any loop, are run on the main thread (native.c).
			return true
		}
		return false
	}
	return true
}

// describeMain says how p reaches what's the main thread's, for a
// message: "calls bump, which reads count, which is state (line 12)",
// "calls buzz, which calls haptic, a platform fn the main thread runs".
func (c *Checker) describeMain(p mainPath) string {
	s := c.describeVia(p)
	if p.closure != nil {
		return fmt.Sprintf("makes a closure%s that %s", c.lineOf(p.closure.Node), s)
	}
	return s
}

// describeVia is describeMain without the closure that's made.
func (c *Checker) describeVia(p mainPath) string {
	leaf := p.use.what + c.lineOf(p.use.at)
	if p.use.native && p.leaf != nil {
		leaf = "calls " + p.leaf.name + ", a platform fn the main thread runs"
		if p.via == p.leaf {
			return leaf
		}
	}
	switch {
	case p.via == nil:
		return leaf
	case p.use.native || p.leaf == nil || p.leaf == p.via:
		return fmt.Sprintf("calls %s, which %s", p.via.name, leaf)
	}
	return fmt.Sprintf("calls %s, which (through %s) %s", p.via.name, p.leaf.name, leaf)
}

// ---- A server's handler, with workers ----

// A loopCall is a call whose closure arguments run on threads of the
// callee's own: http.serve's handler and onError, given workers.
type loopCall struct {
	call  *syntax.CallExpr
	what  string        // "serve"
	args  []syntax.Expr // the closures' arguments
	names []string      // their parameters' names
	ctx   *FuncCtx      // where the call is
}

// loopParams is, per function that takes them, the parameter whose
// value says the closures run on other threads (any but the literal 1)
// and the closures' parameters.
var loopParams = map[string]struct {
	when     string
	closures []string
}{
	"platform/http.serve": {"workers", []string{"handler", "onError"}},
}

// noteLoopCall records a call of f whose closures run on other threads,
// for finalize's check (checkLoopCalls).
func (c *Checker) noteLoopCall(e *syntax.CallExpr, f *Function, args []syntax.Expr) {
	if f.Pkg == nil || f.Recv != nil {
		return
	}
	lp, ok := loopParams[f.Pkg.Path+"."+f.name]
	if !ok {
		return
	}
	lc := &loopCall{call: e, what: f.name, ctx: c.ctx}
	threaded := false
	for i, p := range f.Sig.Params {
		if i >= len(args) || args[i] == nil {
			continue
		}
		if p.Name == lp.when {
			threaded = !isIntLit(args[i], 1)
		}
		for _, name := range lp.closures {
			if p.Name == name {
				lc.args = append(lc.args, args[i])
				lc.names = append(lc.names, name)
			}
		}
	}
	if threaded {
		c.loopCalls = append(c.loopCalls, lc)
	}
}

func isIntLit(e syntax.Expr, n int64) bool {
	if l, ok := unparen(e).(*syntax.BasicLit); ok && l.Kind == syntax.INT {
		return l.Value == fmt.Sprint(n)
	}
	return false
}

// loopCheck is one loopCall's walk: what it has seen.
type loopCheck struct {
	lc       *loopCall
	name     string // the argument's parameter
	t        map[*FuncCtx]mainPath
	makes    map[*Function]*mainPath // what a function's closures reach (nil: nothing)
	seenVars map[*Var]bool
	seenGlob map[*Global]bool
	reported bool
}

// checkLoopCalls reports each loopCall whose closures reach what's the
// main thread's: through the closures written in the argument, the
// locals it names (their initializers), the functions it's built by
// (the closures they make) and the functions named in it.
func (c *Checker) checkLoopCalls(t map[*FuncCtx]mainPath) {
	for _, lc := range c.loopCalls {
		for i, a := range lc.args {
			k := &loopCheck{lc: lc, name: lc.names[i], t: t, makes: map[*Function]*mainPath{}, seenVars: map[*Var]bool{}, seenGlob: map[*Global]bool{}}
			c.loopExpr(k, a)
		}
	}
}

func (c *Checker) loopError(k *loopCheck, help string, format string, args ...any) {
	if k.reported {
		return
	}
	k.reported = true
	what := "the " + k.name
	if k.name == "onError" {
		what = "onError"
	}
	c.errorf(k.lc.args[indexOf(k.lc.names, k.name)], diag.SpawnCapturesState, "with workers, %s runs %s on threads of its own, and %s: %s", k.lc.what, what, fmt.Sprintf(format, args...), help)
}

// The help of loopError's messages.
const (
	helpState  = "what the threads share is made before serve: read what it needs into a let there, and use that"
	helpVar    = "copy it into a let before serve, and use that"
	helpNative = "call it before serve, and use what it gives, or serve without workers"
)

// helpOf is the help for a path's use.
func helpOf(p mainPath) string {
	if p.use.native || p.use.host {
		return helpNative
	}
	return helpState
}

func indexOf(xs []string, s string) int {
	for i, x := range xs {
		if x == s {
			return i
		}
	}
	return 0
}

// loopExpr walks an expression the main thread evaluates to make what
// runs on the loops.
func (c *Checker) loopExpr(k *loopCheck, e syntax.Expr) {
	if e == nil || k.reported {
		return
	}
	syntax.Inspect(e, func(n syntax.Node) bool {
		if k.reported {
			return false
		}
		switch n := n.(type) {
		case *syntax.LambdaExpr:
			if x := c.info.Ctxs[n]; x != nil {
				c.loopClosure(k, x)
			}
			return false
		case *syntax.CallExpr:
			if call := c.info.Calls[n]; call != nil && call.Func != nil {
				if p := c.makesMain(k, call.Func); p != nil {
					c.loopError(k, helpOf(*p), "it's made by %s, which %s", call.Func.name, c.describeMain(*p))
					return false
				}
			}
			// The callee by name isn't a value the loops hold: its
			// receiver and arguments are.
			switch f := unparen(n.Fun).(type) {
			case *syntax.Ident:
			case *syntax.MemberExpr:
				c.loopExpr(k, f.X)
			default:
				c.loopExpr(k, n.Fun)
			}
			if n.Args != nil {
				for _, a := range n.Args.List {
					c.loopExpr(k, a.Value)
				}
			}
			if n.Block != nil {
				c.loopNode(k, n.Block)
			}
			return false
		case *syntax.Ident:
			c.loopName(k, n)
		}
		return true
	})
}

// loopNode walks a block the way loopExpr walks an expression (a
// trailing closure's).
func (c *Checker) loopNode(k *loopCheck, n syntax.Node) {
	if x := c.info.Ctxs[n]; x != nil {
		c.loopClosure(k, x)
	}
}

// loopName follows a name in what makes the closures: a local's
// initializer, a function named as a value, a file's let.
func (c *Checker) loopName(k *loopCheck, id *syntax.Ident) {
	switch o := c.info.Uses[id].(type) {
	case *Var:
		if k.seenVars[o] {
			return
		}
		k.seenVars[o] = true
		if o.Kind == LocalFnVar && o.Fn != nil && o.Fn.Ctx != nil {
			if p, ok := k.t[o.Fn.Ctx]; ok {
				c.loopError(k, helpOf(p), "%s %s", o.name, c.describeMain(p))
			}
			return
		}
		if init := c.localInit(o); init != nil {
			c.loopExpr(k, init)
		}
	case *Function:
		if o.Ctx != nil {
			if p, ok := k.t[o.Ctx]; ok {
				c.loopError(k, helpOf(p), "%s %s", o.name, c.describeMain(p))
			}
		}
	case *Global:
		if k.seenGlob[o] {
			return
		}
		k.seenGlob[o] = true
		if u := c.globalMain(o, id); u != nil {
			help := helpState
			if o.Kind == VarGlobal {
				help = helpVar
			}
			c.loopError(k, help, "it %s", u.what)
			return
		}
		if o.Value != nil && o.Pkg == c.pkgOf(k.lc.ctx) {
			c.loopExpr(k, o.Value)
		}
	}
}

// pkgOf is the package a context's code is in.
func (c *Checker) pkgOf(x *FuncCtx) *Package {
	for ; x != nil; x = x.Parent {
		if x.Func != nil {
			return x.Func.Pkg
		}
	}
	return c.pkg
}

// loopClosure checks a closure that runs on the loops: what it reaches,
// and what it captures from the main thread's code around it.
func (c *Checker) loopClosure(k *loopCheck, x *FuncCtx) {
	if p, ok := k.t[x]; ok {
		c.loopError(k, helpOf(p), "its closure%s %s", c.lineOf(x.Node), c.describeMain(p))
		return
	}
	for _, v := range x.Captures {
		if k.reported {
			return
		}
		if v.Kind == SelfVar {
			continue // a struct's self: a value (a store's is the env, which reaching reports)
		}
		if v.Mutable && (v.Assigned || v.AssignedInClosure) {
			c.loopError(k, helpVar, "its closure%s uses %s, a var the main thread may change while they run it", c.lineOf(x.Node), v.name)
			return
		}
		if !IsInvalid(v.Type) && !shareable(v.Type) {
			c.loopError(k, helpState, "its closure%s uses %s (%s), which is the main thread's", c.lineOf(x.Node), v.name, aType(v.Type))
			return
		}
		if k.seenVars[v] {
			continue
		}
		k.seenVars[v] = true
		if v.Kind == LocalFnVar && v.Fn != nil && v.Fn.Ctx != nil {
			if p, ok := k.t[v.Fn.Ctx]; ok {
				c.loopError(k, helpOf(p), "its closure%s calls %s, which %s", c.lineOf(x.Node), v.name, c.describeMain(p))
			}
			continue
		}
		if init := c.localInit(v); init != nil {
			c.loopExpr(k, init)
		}
	}
}

func (c *Checker) lineOf(n syntax.Node) string {
	if n == nil {
		return ""
	}
	return fmt.Sprintf(" (line %d)", c.fset.Position(n.Range().Start).Line)
}

// makesMain is whether the closures f makes (or what it calls makes,
// and may return) reach what's the main thread's: what serve's handler
// is built by runs on the main thread, and only its closures on the
// loops.
func (c *Checker) makesMain(k *loopCheck, f *Function) *mainPath {
	if p, ok := k.makes[f]; ok {
		return p
	}
	k.makes[f] = nil // a cycle: nothing more there
	if f.Ctx == nil {
		return nil
	}
	var found *mainPath
	for x, p := range k.t {
		if x.Parent == f.Ctx && x.IsClosure() {
			q := mainPath{use: p.use, via: p.via, closure: x, leaf: p.leaf}
			if found == nil || x.Node.Range().Start < found.closure.Node.Range().Start {
				found = &q
			}
		}
	}
	if found == nil {
		for _, g := range f.Ctx.calls {
			if p := c.makesMain(k, g); p != nil {
				found = &mainPath{use: p.use, via: g, leaf: p.leaf}
				break
			}
		}
	}
	k.makes[f] = found
	return found
}

// localInit is the expression a local let (or a var never assigned
// again) was declared with: nil for a parameter, a pattern's binding,
// or one that's changed.
func (c *Checker) localInit(v *Var) syntax.Expr {
	if v.Kind != LocalVar || v.Bound || v.Ctx == nil || v.Ctx.Node == nil || v.Assigned || v.AssignedInClosure {
		return nil
	}
	if c.localInits == nil {
		c.localInits = map[*Var]syntax.Expr{}
	}
	if e, ok := c.localInits[v]; ok {
		return e
	}
	var found syntax.Expr
	syntax.Inspect(v.Ctx.Node, func(n syntax.Node) bool {
		if found != nil {
			return false
		}
		d, ok := n.(*syntax.LetDecl)
		if !ok {
			return true
		}
		if p, ok := d.Pattern.(*syntax.BindPat); ok && c.info.Defs[p.Name] == v {
			found = d.Value
		}
		return true
	})
	c.localInits[v] = found
	return found
}

// nativeChain names the platform fn of the main thread's that calling f
// reaches: "haptic, a platform fn the main thread runs", or "buzz, which
// calls haptic, ...".
func (c *Checker) nativeChain(f *Function, p mainPath) string {
	if p.leaf == f {
		return f.name + ", a platform fn the main thread runs"
	}
	return f.name + ", which " + c.describeMain(p)
}

// workerNatives reports a worker's fn that calls a platform fn of the
// main thread's: the worker runs on a thread of its own.
func (c *Checker) workerNatives(main map[*FuncCtx]mainPath) {
	for _, p := range c.pkgs {
		for _, t := range p.Types {
			if t.Kind != WorkerType || t.Comp == nil {
				continue
			}
			roots := []*FuncCtx{t.Comp.Ctx}
			for _, name := range sortedMethodNames(t) {
				if f := t.Methods[name]; f.Ctx != nil {
					roots = append(roots, f.Ctx)
				}
			}
			for _, r := range roots {
				if r == nil {
					continue
				}
				for _, f := range r.calls {
					if f.Recv == t || f.Ctx == nil {
						continue
					}
					if q, ok := main[f.Ctx]; ok && q.use.native {
						c.errorf(r.Node, diag.WorkerCapturesState, "worker %s calls %s: the worker runs on a thread of its own; call it on the main thread and pass what it gives to a pub fn", t.name, c.nativeChain(f, q))
					}
				}
			}
		}
	}
}
