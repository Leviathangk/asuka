package ir

import (
	mbits "math/bits"

	bc "github.com/egoist/asuka/lang/bytecode"
)

var (
	borrowsFromTable [256]bool
	allocsTable      [256]bool
)

func init() {
	for _, n := range splitNames("IDX IDXF GETF GETP UNBOX") {
		borrowsFromTable[op(n)] = true
	}
	for _, n := range splitNames("TOSTR CONCAT INTERP BOX NEWS NEWA NEWE NEWM CLOS") {
		allocsTable[op(n)] = true
	}
}

// Values let go of after their last read.
// (See original doc comment for full design rationale.)
func (o *optimizer) releaseTemps() {
	f := o.f
	spans := f.tempSpans
	f.tempSpans = nil
	if len(spans) == 0 || len(f.Code) == 0 {
		return
	}
	code := f.Code
	n := len(code)
	// spans by register, for covered: few each.
	hasAny := false
	for _, s := range spans {
		if s.reg >= 0 && s.reg < o.n && f.Kinds[s.reg] == bc.KRef {
			hasAny = true
			break
		}
	}
	if !hasAny {
		return
	}
	byReg := make([][]tempSpan, o.n)
	for _, s := range spans {
		if s.reg >= 0 && s.reg < o.n && f.Kinds[s.reg] == bc.KRef {
			byReg[s.reg] = append(byReg[s.reg], s)
		}
	}
	covered := func(r, i int) bool {
		for _, s := range byReg[r] {
			if s.start <= i && i < s.end {
				return true
			}
		}
		return false
	}
	o.ensureCFG()
	live := o.liveness()

	var before map[int][]int32
	var after map[int][]int32
	count := 0
	w := (o.n + 63) / 64
	if cap(o.liveTmp) < w {
		o.liveTmp = make([]uint64, w)
	}
	cur := regset(o.liveTmp[:w])

	checkAfter := func(i, end, r int, in *Instr, out regset) {
		if r >= o.n || len(byReg[r]) == 0 || out.has(r) || !covered(r, i) || o.writesReg(in, r) {
			return
		}
		if after != nil && has32(after[i], int32(r)) {
			return
		}
		if o.worthClearing(i+1, end, r) {
			if after == nil {
				after = map[int][]int32{}
			}
			after[i] = append(after[i], int32(r))
			count++
		}
	}

	// After a last read.
	for b := range o.blocks {
		o.liveOut(live, b, cur)
		bl := &o.blocks[b]
		for i := bl.end - 1; i >= bl.start; i-- {
			in := &code[i]
			info := &opInfos[in.Op]
			if !info.unknown && !info.term && info.jump < 0 && !borrowsFromTable[in.Op] {
				for k := uint8(0); k < info.nuses; k++ {
					if r := int(in.Args[info.uses[k]]); r != bc.None {
						checkAfter(i, bl.end, r, in, cur)
					}
				}
				if info.inout >= 0 {
					checkAfter(i, bl.end, int(in.Args[info.inout]), in, cur)
				}
				if info.block >= 0 {
					if st, cnt := o.blockRange(in); cnt > 0 {
						for r := st; r < st+cnt; r++ {
							checkAfter(i, bl.end, r, in, cur)
						}
					}
				}
			}
			if r := kill(in); r >= 0 {
				cur.del(r)
			}
			o.addReads(in, cur)
			o.throwLive(i, live, cur)
		}
	}
	// As a block it's dead in starts, come to from one it's live out of
	// (a loop's way out). Not a handler's (its first instruction takes
	// the error).
	if len(o.blocks) > 1 {
		var handler []bool
		if len(f.Handlers) > 0 {
			handler = make([]bool, n+1)
			for _, h := range f.Handlers {
				if t := f.labels[h.Target]; t >= 0 && t <= n {
					handler[t] = true
				}
			}
		}
		out := cur
		for p := range o.blocks {
			o.liveOut(live, p, out)
			for _, sb := range o.blocks[p].succ() {
				bl := &o.blocks[sb]
				start := bl.start
				if (handler != nil && handler[start]) || code[start].Op == opCATCH {
					continue
				}
				for wi, bits := range out {
					for bits &^= live[sb][wi]; bits != 0; bits &= bits - 1 {
						r := wi*64 + mbits.TrailingZeros64(bits)
						if r >= o.n || len(byReg[r]) == 0 || (before != nil && has32(before[start], int32(r))) || !covered(r, start) {
							continue
						}
						if o.worthClearing(start, bl.end, r) {
							if before == nil {
								before = map[int][]int32{}
							}
							before[start] = append(before[start], int32(r))
							count++
						}
					}
				}
			}
		}
	}
	if count == 0 {
		return
	}
	moved := make([]Instr, 0, n+count)
	if cap(o.idx) < n+1 {
		o.idx = make([]int, n+1)
	}
	newIdx := o.idx[:n+1]
	for i := range code {
		// A label at i is at its clears before it: a jump there clears.
		newIdx[i] = len(moved)
		if before != nil {
			for _, r := range before[i] {
				moved = append(moved, Instr{Op: opCLR, Args: [5]int32{r}, Line: code[i].Line})
			}
		}
		moved = append(moved, code[i])
		if after != nil {
			for _, r := range after[i] {
				moved = append(moved, Instr{Op: opCLR, Args: [5]int32{r}, Line: code[i].Line})
			}
		}
	}
	newIdx[n] = len(moved)
	f.Code = moved
	for l, i := range f.labels {
		if i >= 0 {
			f.labels[l] = newIdx[i]
		}
	}
	o.changed = true
	o.cfgDirty = true
}

func has32(s []int32, r int32) bool {
	for _, x := range s {
		if x == r {
			return true
		}
	}
	return false
}

// worthClearing reports whether clearing r before code[from:end) (the
// rest of its block) lets its value go before something may allocate:
// a call or a value made comes before r is written or cleared there, or
// r isn't, and it goes on to other blocks.
func (o *optimizer) worthClearing(from, end, r int) bool {
	code := o.f.Code
	for k := from; k < end; k++ {
		c := &code[k]
		if c.Op == opNOP {
			continue
		}
		info := &opInfos[c.Op]
		if info.unknown || !info.pure || allocsTable[c.Op] {
			return true
		}
		if o.writesReg(c, r) {
			return false
		}
	}
	return true
}
