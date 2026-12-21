package ir

import (
	"runtime"
	"sort"
	"sync"
	"sync/atomic"

	bc "github.com/egoist/asuka/lang/bytecode"
)

const (
	inlineCode   = 40   // instructions
	inlineRegs   = 24   // registers
	inlineBudget = 2048 // the registers a caller may grow to
	inlineGrowth = 1024 // the instructions a caller may grow by, a round
	inlineRounds = 2    // a closure passed to an inlined function is inlined in the second
)

// snapshot is a function as it's copied: as it was once what it calls
// was inlined in it (and optimized), its own inlined bodies' ranges as
// instructions' indexes.
type snapshot struct {
	code         []Instr
	labels       []int
	kinds        []bc.Kind
	inlines      []snapInline
	hasRef       bool
	selfRec      bool
	callees      []int  // distinct CALL targets in code
	paramWritten uint64 // bitmask of parameters 0..63 written or used in block (for fast argSrc)
	allWritten   bool
}

type snapInline struct {
	start, end, fn int
	line           int32
}

func snap(p *Program, fi int, g *Func) *snapshot {
	s := &snapshot{
		code:   append([]Instr(nil), g.Code...),
		labels: append([]int(nil), g.labels...),
		kinds:  append([]bc.Kind(nil), g.Kinds...),
	}
	for _, k := range g.Kinds {
		if k == bc.KRef {
			s.hasRef = true
			break
		}
	}
	for _, in := range g.Inlines {
		s.inlines = append(s.inlines, snapInline{g.labels[in.Start], g.labels[in.End], in.Func, in.Line})
	}
	nparams := g.NParams
	if nparams > 64 {
		s.allWritten = true
	}
	// Precompute callees and written parameters once per snapshot.
	o := optimizer{p: p, f: g, n: len(g.Kinds)}
	for j := range s.code {
		in := &s.code[j]
		if in.Op == opCALL {
			t := int(in.Args[1])
			if t == fi {
				s.selfRec = true
			}
			seen := false
			for _, c := range s.callees {
				if c == t {
					seen = true
					break
				}
			}
			if !seen {
				s.callees = append(s.callees, t)
			}
		}
		if s.allWritten || nparams == 0 || in.Op == opCAP {
			continue
		}
		info := &opInfos[in.Op]
		if info.unknown {
			s.allWritten = true
			continue
		}
		if r := kill(in); r >= 0 && r < nparams {
			s.paramWritten |= 1 << r
		}
		if info.maydef >= 0 && int(in.Args[info.maydef]) < nparams {
			s.paramWritten |= 1 << in.Args[info.maydef]
		}
		if info.inout >= 0 && int(in.Args[info.inout]) < nparams {
			s.paramWritten |= 1 << in.Args[info.inout]
		}
		if info.block >= 0 {
			if b, cnt := o.blockRange(in); cnt > 0 && b < nparams {
				for r := b; r < b+cnt && r < nparams; r++ {
					s.paramWritten |= 1 << r
				}
			}
		}
	}
	return s
}

func (s *snapshot) callsFunc(callee int) bool {
	if s.selfRec {
		return true
	}
	for _, c := range s.callees {
		if c == callee {
			return true
		}
	}
	return false
}

// inlinable reports whether g may be inlined anywhere.
func inlinable(g *Func) bool {
	if g.Flags&(bc.FAsync|bc.FMut) != 0 || len(g.Handlers) > 0 {
		return false
	}
	if len(g.Code) > inlineCode || len(g.Kinds) > inlineRegs {
		return false
	}
	for _, in := range g.Code {
		switch in.Op {
		case opAWAIT, opYIELD, opCATCH, opRETHROW, opUNTRACK, opRETRACK:
			return false
		}
	}
	return true
}

// suspends reports whether f may suspend (its C is resumable).
func suspends(f *Func) bool {
	if f.Flags&bc.FAsync != 0 {
		return true
	}
	for _, in := range f.Code {
		if in.Op == opAWAIT || in.Op == opYIELD {
			return true
		}
	}
	return false
}

// inlineAll inlines what it may into every function, callees first (so
// what's copied is what they came to), running the passes again over
// the functions it changed.
func (p *Program) inlineAll(o *optimizer) {
	nfuncs := len(p.Funcs)
	snaps := make([]*snapshot, nfuncs)
	// Count which functions are ever referenced by CALL or CLOS: functions
	// never called by another function (tests, components, entry points)
	// cannot be inlined into anything, so their inlining + re-optimization
	// runs in parallel after all callees have their snapshots.
	called := make([]bool, nfuncs)
	for _, f := range p.Funcs {
		for i := range f.Code {
			op := f.Code[i].Op
			if op == opCALL || op == opCLOS {
				called[f.Code[i].Args[1]] = true
			}
		}
	}
	done := make([]bool, nfuncs)
	var visit func(fi int)
	visit = func(fi int) {
		if done[fi] {
			return
		}
		done[fi] = true
		f := p.Funcs[fi]
		for _, in := range f.Code {
			if in.Op == opCALL || in.Op == opCLOS {
				visit(int(in.Args[1]))
			}
		}
		if !suspends(f) {
			for round := 0; round < inlineRounds; round++ {
				if !hasCallSite(f) {
					break
				}
				o.reset(f)
				o.ensureCFG()
				if !o.inline(fi, snaps) {
					break
				}
				o.passes()
			}
		}
		if inlinable(f) {
			snaps[fi] = snap(p, fi, f)
		}
	}
	var roots []int
	for fi := range p.Funcs {
		if called[fi] {
			visit(fi)
		} else {
			roots = append(roots, fi)
		}
	}
	if len(roots) < 16 || runtime.GOMAXPROCS(0) <= 1 {
		for _, fi := range roots {
			visit(fi)
		}
		return
	}
	// Ensure all callees of roots are visited first (already true because
	// any callee of a root has called[callee] == true).
	p.inlineRootsParallel(roots, snaps, o)
}

func hasCallSite(f *Func) bool {
	for i := range f.Code {
		op := f.Code[i].Op
		if op == opCALL || op == opCALLC {
			return true
		}
	}
	return false
}

// inlineSite is a call inline replaces: the function called, and for a
// closure the registers its captures are in.
type inlineSite struct {
	g    int
	caps int // a closure's captures' first register, -1: a CALL
	// copied: the CLOS (its index) whose captures, scalars, are copied
	// into registers of their own as it's made (their registers are
	// written before the call), which the body reads; -1: none.
	copied int
}

// sites finds the calls in f that inline may replace.
func (o *optimizer) sites(fi int, snaps []*snapshot) map[int]inlineSite {
	f := o.f
	code := f.Code
	var out map[int]inlineSite
	ok := func(i, g int) bool {
		s := snaps[g]
		if s == nil || g == fi || s.callsFunc(fi) {
			return false
		}
		if o.handlerOf[i] >= 0 && s.hasRef {
			return false
		}
		return true
	}
	var preds [][]int
	for i := range code {
		in := &code[i]
		switch in.Op {
		case opCALL:
			g := int(in.Args[1])
			if int(in.Args[3]) == o.p.Funcs[g].NParams && ok(i, g) {
				if out == nil {
					out = map[int]inlineSite{}
				}
				out[i] = inlineSite{g: g, caps: -1, copied: -1}
			}
		case opCALLC:
			if preds == nil {
				preds = o.preds()
			}
			// The closure a CLOS made, the last write of its register on
			// every way here, its captures' registers not written since.
			c := int(in.Args[1])
			j, clean := o.madeBy(i, c, preds)
			if j < 0 {
				continue
			}
			w := &code[j]
			g := int(w.Args[1])
			caps, n := int(w.Args[2]), int(w.Args[3])
			gf := o.p.Funcs[g]
			if int(in.Args[3]) != gf.NParams || len(gf.CapKinds) != n || !ok(i, g) {
				continue
			}
			if clean {
				if out == nil {
					out = map[int]inlineSite{}
				}
				out[i] = inlineSite{g: g, caps: caps, copied: -1}
				continue
			}
			// Its captures' registers are written on the way (an argument
			// block's, reused): scalars are copied as it's made.
			scalars := true
			for _, k := range gf.CapKinds {
				if k == bc.KRef {
					scalars = false
					break
				}
			}
			if scalars {
				if out == nil {
					out = map[int]inlineSite{}
				}
				out[i] = inlineSite{g: g, caps: -1, copied: j}
			}
		}
	}
	return out
}

// preds are each block's predecessors (by jumps, falls and throws).
func (o *optimizer) preds() [][]int {
	ps := make([][]int, len(o.blocks))
	for b := range o.blocks {
		for _, s := range o.blocks[b].succ() {
			ps[s] = append(ps[s], b)
		}
		for _, s := range o.blockExc(b) {
			ps[s] = append(ps[s], b)
		}
	}
	return ps
}

// madeBy is the CLOS (its index) that made the closure in register c
// that the instruction at i calls.
func (o *optimizer) madeBy(i, c int, preds [][]int) (int, bool) {
	clos, on := o.lastDef(i, c, preds)
	if clos < 0 || o.f.Code[clos].Op != opCLOS {
		return -1, false
	}
	code := o.f.Code
	caps, n := int(code[clos].Args[2]), int(code[clos].Args[3])
	for _, k := range on {
		for r := caps; r < caps+n; r++ {
			if o.writesReg(&code[k], r) {
				return clos, false
			}
		}
	}
	return clos, true
}

// inline replaces f's calls that it may with their callees' bodies,
// reporting whether it replaced any.
func (o *optimizer) inline(fi int, snaps []*snapshot) bool {
	f := o.f
	sites := o.sites(fi, snaps)
	if len(sites) == 0 {
		return false
	}
	base := map[int]int{} // a callee's registers in f, one set per callee: its bodies never run at once
	nlabels := len(f.labels)
	type placed struct {
		l  Label
		at int
	}
	var places []placed
	label := func(at int) Label {
		l := f.NewLabel()
		places = append(places, placed{l, at})
		return l
	}
	// The copies of closures' captures their inlined bodies read.
	var copies map[int]int // a CLOS's index → its copies' first register
	for _, s := range sites {
		if s.copied >= 0 {
			if copies == nil {
				copies = map[int]int{}
			}
			if copies[s.copied] == 0 {
				copies[s.copied] = len(f.Kinds)
				f.Kinds = append(f.Kinds, o.p.Funcs[s.g].CapKinds...)
			}
		}
	}
	// The instructions labels are at: a block starts there.
	if cap(o.targeted) < len(f.Code)+1 {
		o.targeted = make([]bool, len(f.Code)+1)
	}
	targets := o.targeted[:len(f.Code)+1]
	clear(targets)
	for _, at := range f.labels {
		if at >= 0 && at <= len(f.Code) {
			targets[at] = true
		}
	}
	if cap(o.idx) < len(f.Code)+1 {
		o.idx = make([]int, len(f.Code)+1)
	}
	newIdx := o.idx[:len(f.Code)+1]
	out := make([]Instr, 0, len(f.Code)+len(sites)*16)
	inlined := false
	for i, call := range f.Code {
		newIdx[i] = len(out)
		if copies != nil {
			if c0, ok := copies[i]; ok {
				out = append(out, call)
				for k := range int(call.Args[3]) {
					out = append(out, Instr{Op: opMOV, Args: [5]int32{int32(c0 + k), call.Args[2] + int32(k)}, Line: call.Line})
				}
				continue
			}
		}
		site, ok := sites[i]
		if ok && site.copied >= 0 {
			site.caps = copies[site.copied]
		}
		if !ok || len(out)-i > inlineGrowth {
			out = append(out, call)
			continue
		}
		s := snaps[site.g]
		g := o.p.Funcs[site.g]
		r0, ok := base[site.g]
		if !ok {
			if len(f.Kinds)+len(s.kinds) > inlineBudget {
				out = append(out, call)
				continue
			}
			r0 = len(f.Kinds)
			f.Kinds = append(f.Kinds, s.kinds...)
			base[site.g] = r0
		}
		inlined = true
		line := call.Line
		dst := call.Args[0]
		mov := func(k bc.Kind, d, s int32) Instr {
			if k == bc.KRef {
				return Instr{Op: opMOVR, Args: [5]int32{d, s}, Line: line}
			}
			return Instr{Op: opMOV, Args: [5]int32{d, s}, Line: line}
		}
		start := label(len(out))
		// The arguments, as a frame takes them: copied in, but those the
		// body only reads (argSrc).
		var srcBuf [16]int32
		src := o.argSrc(i, call, s, g.NParams, targets, srcBuf[:0])
		for p := 0; p < g.NParams; p++ {
			if src[p] < 0 {
				out = append(out, mov(s.kinds[p], int32(r0+p), call.Args[2]+int32(p)))
			}
		}
		reg := func(x int32) int32 {
			if int(x) < len(src) && src[x] >= 0 {
				return src[x]
			}
			return x + int32(r0)
		}
		// The body, its labels its own.
		var glBuf [16]Label
		var gl []Label
		if len(s.labels) <= len(glBuf) {
			gl = glBuf[:len(s.labels)]
		} else {
			gl = make([]Label, len(s.labels))
		}
		var at map[int][]Label
		for l, idx := range s.labels {
			if idx >= 0 {
				nl := f.NewLabel()
				gl[l] = nl
				if at == nil {
					at = map[int][]Label{}
				}
				at[idx] = append(at[idx], nl)
			}
		}
		end := f.NewLabel()
		var posBuf [inlineCode + 1]int
		posOf := posBuf[:len(s.code)+1]
		for j, in := range s.code {
			posOf[j] = len(out)
			if at != nil {
				for _, l := range at[j] {
					places = append(places, placed{l, len(out)})
				}
			}
			switch in.Op {
			case opRET, opRET0:
				if dst != bc.None {
					if in.Op == opRET {
						out = append(out, mov(f.Kinds[dst], dst, reg(in.Args[0])))
					} else if f.Kinds[dst] == bc.KRef {
						out = append(out, Instr{Op: opKNONE, Args: [5]int32{dst}, Line: line})
					} else {
						out = append(out, Instr{Op: opKSMALL, Args: [5]int32{dst, 0}, Line: line})
					}
				}
				out = append(out, Instr{Op: opJMP, Args: [5]int32{int32(end)}, Line: in.Line})
				continue
			case opCAP:
				mop := opMOV
				if g.CapKinds[in.Args[1]] == bc.KRef {
					mop = opMOVR
				}
				out = append(out, Instr{Op: mop, Args: [5]int32{in.Args[0] + int32(r0), int32(site.caps) + in.Args[1]}, Line: in.Line})
				continue
			}
			c := in
			for k, kind := range bc.Ops[in.Op].Operands {
				switch {
				case kind == bc.Reg && c.Args[k] != bc.None:
					c.Args[k] = reg(c.Args[k])
				case kind == bc.Off:
					c.Args[k] = int32(gl[int(c.Args[k])])
				}
			}
			out = append(out, c)
		}
		posOf[len(s.code)] = len(out)
		if at != nil {
			for _, l := range at[len(s.code)] {
				places = append(places, placed{l, len(out)})
			}
		}
		places = append(places, placed{end, len(out)})
		// What was inlined in it, inside it.
		for _, in := range s.inlines {
			f.Inlines = append(f.Inlines, Inline{Start: label(posOf[in.start]), End: label(posOf[in.end]), Func: in.fn, Line: in.line})
		}
		// Its frame's references let go of, as it returns (a parameter
		// read in place isn't its).
		if s.hasRef {
			for r, k := range s.kinds {
				if k == bc.KRef && (r >= len(src) || src[r] < 0) {
					out = append(out, Instr{Op: opCLR, Args: [5]int32{int32(r0 + r)}, Line: line})
				}
			}
		}
		f.Inlines = append(f.Inlines, Inline{Start: start, End: label(len(out)), Func: site.g, Line: line})
		// Its arrays of sized integers (what it reads of them) are f's.
		f.Flags |= o.p.Funcs[site.g].Flags & bc.FSized
	}
	if !inlined {
		return false
	}
	newIdx[len(f.Code)] = len(out)
	for l := 0; l < nlabels; l++ {
		if f.labels[l] >= 0 {
			f.labels[l] = newIdx[f.labels[l]]
		}
	}
	for _, p := range places {
		f.labels[p.l] = p.at
	}
	f.Code = out
	o.n = len(f.Kinds)
	o.cfgDirty = true
	o.hasNop = false
	// Innermost first: an inner range is no longer than the one it's in.
	sort.SliceStable(f.Inlines, func(a, b int) bool {
		sa, ea := f.labels[f.Inlines[a].Start], f.labels[f.Inlines[a].End]
		sb, eb := f.labels[f.Inlines[b].Start], f.labels[f.Inlines[b].End]
		return ea-sa < eb-sb
	})
	return true
}

func (o *optimizer) argSrc(i int, call Instr, s *snapshot, nparams int, targets []bool, dst []int32) []int32 {
	if cap(dst) < nparams {
		dst = make([]int32, nparams)
	}
	src := dst[:nparams]
	if s.allWritten {
		return fillNeg(src)
	}
	for p := range src {
		src[p] = -1
		if s.paramWritten&(1<<p) != 0 {
			continue
		}
		a := call.Args[2] + int32(p)
		src[p] = a
		for j := i - 1; j >= 0; j-- {
			in := &o.f.Code[j]
			if (in.Op == opMOVR || in.Op == opMOV) && in.Args[0] == a {
				from := in.Args[1]
				ok := from != a
				for k := j + 1; k < i && ok; k++ {
					ok = !o.writesReg(&o.f.Code[k], int(from))
				}
				if ok {
					src[p] = from
				}
				break
			}
			if o.writesReg(in, int(a)) || targets[j] || opInfos[in.Op].term {
				break
			}
		}
	}
	return src
}

func (p *Program) inlineRootsParallel(roots []int, snaps []*snapshot, o *optimizer) {
	p.initConstMaps()
	workers := runtime.GOMAXPROCS(0)
	if workers > 8 {
		workers = 8
	}
	type pendingConsts struct {
		ints   []int64
		floats []float64
	}
	pending := make([]pendingConsts, len(roots))
	var next atomic.Int64
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			wo := &optimizer{p: p, skip: o.skip, parallel: true}
			for {
				idx := int(next.Add(1) - 1)
				if idx >= len(roots) {
					return
				}
				fi := roots[idx]
				f := p.Funcs[fi]
				if suspends(f) {
					continue
				}
				wo.reset(f)
				for round := 0; round < inlineRounds; round++ {
					if !hasCallSite(f) {
						break
					}
					wo.ensureCFG()
					if !wo.inline(fi, snaps) {
						break
					}
					wo.passes()
				}
				if len(wo.localInts) > 0 || len(wo.localFloats) > 0 {
					pending[idx] = pendingConsts{
						ints:   append([]int64(nil), wo.localInts...),
						floats: append([]float64(nil), wo.localFloats...),
					}
				}
			}
		}()
	}
	wg.Wait()
	for idx, fi := range roots {
		pc := &pending[idx]
		if len(pc.ints) == 0 && len(pc.floats) == 0 {
			continue
		}
		var imap []int32
		if len(pc.ints) > 0 {
			imap = make([]int32, len(pc.ints))
			for j, v := range pc.ints {
				imap[j] = int32(o.intConst(v))
			}
		}
		var fmap []int32
		if len(pc.floats) > 0 {
			fmap = make([]int32, len(pc.floats))
			for j, v := range pc.floats {
				fmap[j] = int32(o.floatConst(v))
			}
		}
		code := p.Funcs[fi].Code
		for i := range code {
			in := &code[i]
			switch in.Op {
			case opKINT:
				if in.Args[1] < 0 {
					in.Args[1] = imap[-in.Args[1]-1]
				}
			case opDIVIK, opMODIK:
				if in.Args[2] < 0 {
					in.Args[2] = imap[-in.Args[2]-1]
				}
			case opKFLOAT:
				if in.Args[1] < 0 {
					in.Args[1] = fmap[-in.Args[1]-1]
				}
			}
		}
	}
}

func fillNeg(xs []int32) []int32 {
	for i := range xs {
		xs[i] = -1
	}
	return xs
}
