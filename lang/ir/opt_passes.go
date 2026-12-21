package ir

import (
	"math"
	"math/bits"

	bc "github.com/egoist/asuka/lang/bytecode"
)

// Lookup tables indexed by bc.Op (avoids string switches and map lookups).
var (
	inverseOp    [256]bc.Op
	inverseSwap  [256]bool
	isCondJump   [256]bool
	freshOp      [256]bool
	cseOpTable   [256]bool
	selectKonst  [256]bool
)

func init() {
	setInv := func(a, b bc.Op, swap bool) {
		inverseOp[a] = b
		inverseSwap[a] = swap
		isCondJump[a] = true
	}
	setInv(opJT, opJF, false)
	setInv(opJF, opJT, false)
	setInv(opJNONE, opJSOME, false)
	setInv(opJSOME, opJNONE, false)
	setInv(opJLTI, opJLEI, true)
	setInv(opJLEI, opJLTI, true)
	setInv(opJEQI, opJNEI, false)
	setInv(opJNEI, opJEQI, false)
	setInv(opJLTIS, opJGEIS, false)
	setInv(opJGEIS, opJLTIS, false)
	setInv(opJLEIS, opJGTIS, false)
	setInv(opJGTIS, opJLEIS, false)
	setInv(opJEQIS, opJNEIS, false)
	setInv(opJNEIS, opJEQIS, false)

	for _, n := range splitNames("NEWS NEWA NEWE NEWM CLOS BOX") {
		freshOp[op(n)] = true
	}
	for _, n := range splitNames("ADDI SUBI MULI DIVI MODI NEGI WADDI WSUBI WMULI ADDIK EQI NEI LTI LEI BAND BOR BXOR BNOT SHL SHR " +
		"ADDF SUBF MULF DIVF MODF NEGF EQF NEF LTF LEF I2F F2I NOT ISNONE LTS EQ NE LEN ECASE ISSHAPE " +
		"ADDIS SUBIS MULIS DIVIS MODIS DIVIK MODIK GETF GETP IDX IDXF") {
		cseOpTable[op(n)] = true
	}
	for _, x := range []bc.Op{opADDI, opSUBI, opMULI, opDIVI, opMODI, opWADDI, opWSUBI, opEQI, opNEI, opLTI, opLEI} {
		selectKonst[x] = true
	}
}

// ---------------------------------------------------------------------
// Handlers, unreachable code, jumps

// dropDeadHandlers drops the handlers whose ranges have nothing that
// throws: what the lowering puts around a change in place, to put the
// place back as an error leaves, when nothing in it can fail.
func (o *optimizer) dropDeadHandlers() {
	f := o.f
	if len(f.Handlers) == 0 {
		return
	}
	hs := f.Handlers[:0]
	for _, h := range f.Handlers {
		s, e, _ := o.handlerRange(h)
		live := false
		for i := s; i < e && i < len(f.Code); i++ {
			if opInfos[f.Code[i].Op].throws {
				live = true
				break
			}
		}
		if live {
			hs = append(hs, h)
		} else {
			o.changed = true
			o.cfgDirty = true
		}
	}
	f.Handlers = hs
}

// unreachable deletes what no path from the function's start reaches:
// a dropped handler's code, what follows a return.
func (o *optimizer) unreachable() {
	if len(o.blocks) <= 1 {
		return
	}
	code := o.f.Code
	n := len(code)
	if cap(o.flowHave) < n {
		o.flowHave = make([]bool, n)
	}
	seen := o.flowHave[:n]
	clear(seen)
	stack := append(o.flowWork[:0], 0)
	for len(stack) > 0 {
		i := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for i < n && !seen[i] {
			seen[i] = true
			in := &code[i]
			info := &opInfos[in.Op]
			if h := o.handlerOf[i]; h >= 0 && info.throws {
				stack = append(stack, h)
			}
			if info.jump >= 0 {
				stack = append(stack, o.target(in))
			}
			if info.term {
				break
			}
			i++
		}
	}
	o.flowWork = stack[:0]
	for i := range code {
		if !seen[i] && code[i].Op != opNOP {
			o.nop(i)
		}
	}
}

// targets marks the instructions a jump or a handler goes to.
func (o *optimizer) targets() []bool {
	code := o.f.Code
	need := len(code) + 1
	if cap(o.targeted) < need {
		o.targeted = make([]bool, need)
	}
	t := o.targeted[:need]
	clear(t)
	for i := range code {
		if opInfos[code[i].Op].jump >= 0 {
			t[o.target(&code[i])] = true
		}
	}
	for _, h := range o.f.Handlers {
		t[o.f.labels[h.Target]] = true
	}
	return t
}

// next is the first instruction from i on that isn't a NOP.
func (o *optimizer) next(i int) int {
	code := o.f.Code
	for i < len(code) && code[i].Op == opNOP {
		i++
	}
	return i
}

// threadJumps sends a jump to a jump where that one goes, deletes jumps
// to the next instruction, makes a jump to a return the return, and
// turns a conditional jump over a jump into the opposite one.
func (o *optimizer) threadJumps() {
	f := o.f
	code := f.Code
	if len(o.blocks) <= 1 && (len(code) == 0 || opInfos[code[len(code)-1].Op].jump < 0) {
		return
	}
	targeted := o.targets()
	for i := range code {
		in := &code[i]
		info := &opInfos[in.Op]
		if info.jump < 0 {
			continue
		}
		j := int(info.jump)
		for hops := 0; hops < 16; hops++ {
			t := o.next(o.target(in))
			if t >= len(code) || code[t].Op != opJMP || t == i {
				break
			}
			if code[t].Args[0] == in.Args[j] {
				break
			}
			in.Args[j] = code[t].Args[0]
			o.changed = true
			o.cfgDirty = true
		}
		t := o.next(o.target(in))
		nx := o.next(i + 1)
		cond := isCondJump[in.Op]
		switch {
		case t == nx && (in.Op == opJMP || cond):
			o.nop(i)
		case in.Op == opJMP && t < len(code) && (code[t].Op == opRET || code[t].Op == opRET0):
			line := in.Line
			*in = code[t]
			in.Line = line
			o.changed = true
			o.cfgDirty = true
		case in.Op == opJMP && t < len(code) && t <= i && o.rotates(t, nx):
			// A loop's jump back to its test, which leaves the loop for
			// what follows the jump: the test, the other way round,
			// jumping back into the loop's body (one jump a turn, not
			// two).
			c := code[t]
			body := f.NewLabel()
			f.labels[body] = o.next(t + 1)
			jj := int(opInfos[c.Op].jump)
			if inverseSwap[c.Op] {
				c.Args[0], c.Args[1] = c.Args[1], c.Args[0]
			}
			c.Op = inverseOp[c.Op]
			c.Args[jj] = int32(body)
			c.Line = in.Line
			*in = c
			o.changed = true
			o.cfgDirty = true
		case cond && nx < len(code) && code[nx].Op == opJMP && !targeted[nx] && t == o.next(nx+1):
			// JF c, L1; JMP L2; L1: — JT c, L2.
			if inverseSwap[in.Op] {
				in.Args[0], in.Args[1] = in.Args[1], in.Args[0]
			}
			in.Op = inverseOp[in.Op]
			in.Args[j] = code[nx].Args[0]
			o.cfgDirty = true
			o.nop(nx)
		}
	}
}

// rotates reports whether the instruction at t is a conditional jump to
// nx (and not to the instruction after it): a loop's test, which a jump
// back to it at nx-1 can be replaced with.
func (o *optimizer) rotates(t, nx int) bool {
	c := &o.f.Code[t]
	if !isCondJump[c.Op] {
		return false
	}
	return o.next(o.target(c)) == nx && o.next(t+1) != nx
}

// hoistConstants moves a constant's load out of a loop, to the
// function's start, when it's its register's only write and no path
// reads the register before it (so every read reads the constant).
func (o *optimizer) hoistConstants() {
	f := o.f
	code := f.Code
	// Quick check: any backward jump?
	hasLoop := false
	for q := range code {
		if opInfos[code[q].Op].jump >= 0 && o.target(&code[q]) <= q {
			hasLoop = true
			break
		}
	}
	if !hasLoop {
		return
	}
	inLoop := make([]bool, len(code))
	hasConstInLoop := false
	for q := range code {
		if opInfos[code[q].Op].jump >= 0 {
			if t := o.target(&code[q]); t <= q {
				for i := t; i <= q; i++ {
					if !inLoop[i] {
						inLoop[i] = true
						op := code[i].Op
						if op == opKSMALL || op == opKINT || op == opKFLOAT {
							hasConstInLoop = true
						}
					}
				}
			}
		}
	}
	if !hasConstInLoop {
		return
	}
	defs := make([]int, o.n)
	for i := range code {
		in := &code[i]
		info := &opInfos[in.Op]
		if info.unknown {
			for r := 0; r < o.n; r++ {
				defs[r]++
			}
			continue
		}
		if r := kill(in); r >= 0 {
			defs[r]++
		}
		if info.maydef >= 0 {
			defs[in.Args[info.maydef]]++
		}
		if info.inout >= 0 {
			defs[in.Args[info.inout]]++
		}
		if info.blockWrites && !o.p.notMut(in) {
			if s, n := o.blockRange(in); n > 0 {
				for r := s; r < s+n; r++ {
					defs[r]++
				}
			}
		}
	}
	// A divisor's or a shift's constant stays by it: the C compiler
	// divides by a constant it sees cheaply (a multiply), by a register
	// it can't prove unchanged slowly.
	literal := make([]bool, o.n)
	for i := range code {
		switch code[i].Op {
		case opDIVI, opMODI, opSHL, opSHR:
			literal[code[i].Args[2]] = true
		}
	}
	live := o.liveness()
	var hoist []Instr
	for i := range code {
		in := &code[i]
		if !inLoop[i] || in.Op != opKSMALL && in.Op != opKINT && in.Op != opKFLOAT {
			continue
		}
		r := int(in.Args[0])
		if defs[r] != 1 || live[0].has(r) || literal[r] {
			continue
		}
		hoist = append(hoist, *in)
		o.nop(i)
	}
	if len(hoist) == 0 {
		return
	}
	f.Code = append(hoist, f.Code...)
	for l, i := range f.labels {
		if i > 0 {
			f.labels[l] = i + len(hoist)
		}
	}
	o.cfgDirty = true
}

// ---------------------------------------------------------------------
// Forward analyses: references known to be none, copies, constants

func (o *optimizer) noneEntry(dst regset) {
	clear(dst)
	f := o.f
	for r := f.NParams; r < o.n; r++ {
		if f.Kinds[r] == bc.KRef {
			dst.add(r)
		}
	}
}

func (o *optimizer) noneStep(i int, s regset) {
	in := &o.f.Code[i]
	wasNone := false
	if in.Op == opMOVR {
		wasNone = s.has(int(in.Args[1]))
	}
	o.delWrites(in, s)
	switch in.Op {
	case opCLR, opKNONE, opTHROW, opRETHROW:
		s.add(int(in.Args[0]))
	case opMOVR:
		if wasNone {
			s.add(int(in.Args[0]))
		}
	case opCPUT, opCPUTP:
		if r := int(in.Args[1]); o.f.Kinds[r] == bc.KRef {
			s.add(r)
		}
	}
}

// noneBefore is what's known none before each instruction: the
// analysis's state at each block's start, and a block's instructions'
// states replayed from it as they're asked for (one block's at a time,
// in a buffer reused).
func (o *optimizer) noneBefore() noneSets {
	nb := len(o.blocks)
	w := (o.n + 63) / 64
	need := nb * w
	if cap(o.noneSlab) < need {
		o.noneSlab = make([]uint64, need)
	}
	slab := o.noneSlab[:need]
	if cap(o.noneIn) < nb {
		o.noneIn = make([]regset, nb)
	}
	in := o.noneIn[:nb]
	for b := range in {
		in[b] = slab[b*w : (b+1)*w : (b+1)*w]
	}
	o.noneEntry(in[0])
	if nb > 1 {
		if cap(o.noneTmp) < w {
			o.noneTmp = make([]uint64, w)
		}
		s := regset(o.noneTmp[:w])
		if cap(o.flowHave) < nb {
			o.flowHave = make([]bool, nb)
		}
		have := o.flowHave[:nb]
		clear(have)
		have[0] = true
		if cap(o.flowQueued) < nb {
			o.flowQueued = make([]bool, nb)
		}
		queued := o.flowQueued[:nb]
		clear(queued)
		queued[0] = true
		work := append(o.flowWork[:0], 0)
		head := 0
		code := o.f.Code
		push := func(b int) {
			if !have[b] {
				in[b].copyFrom(s)
				have[b] = true
			} else if !in[b].intersect(s) {
				return
			}
			if !queued[b] {
				queued[b] = true
				work = append(work, b)
			}
		}
		for head < len(work) {
			b := work[head]
			head++
			queued[b] = false
			s.copyFrom(in[b])
			bl := &o.blocks[b]
			for i := bl.start; i < bl.end; i++ {
				if h := o.handlerOf[i]; h >= 0 && h < len(code) && opInfos[code[i].Op].throws {
					push(o.blockOf[h])
				}
				o.noneStep(i, s)
			}
			for _, sb := range bl.succ() {
				push(sb)
			}
		}
		o.flowWork = work[:0]
		for b := 1; b < nb; b++ {
			if !have[b] {
				o.noneEntry(in[b])
			}
		}
	}
	return noneSets{o: o, in: in, blk: -1, w: w}
}

type noneSets struct {
	o   *optimizer
	in  []regset
	blk int
	w   int
}

// has reports whether register r is known to hold none before
// instruction i.
func (n *noneSets) has(i, r int) bool {
	o := n.o
	b := o.blockOf[i]
	bl := &o.blocks[b]
	if b != n.blk {
		n.blk = b
		size := (bl.end - bl.start) * n.w
		if cap(o.noneBuf) < size {
			o.noneBuf = make([]uint64, size)
		}
		o.noneBuf = o.noneBuf[:size]
		if cap(o.noneTmp) < n.w {
			o.noneTmp = make([]uint64, n.w)
		}
		s := regset(o.noneTmp[:n.w])
		s.copyFrom(n.in[b])
		for k := bl.start; k < bl.end; k++ {
			copy(o.noneBuf[(k-bl.start)*n.w:], s)
			o.noneStep(k, s)
		}
	}
	return o.noneBuf[(i-bl.start)*n.w+r>>6]&(1<<(r&63)) != 0
}

// has reports whether f's code has an instruction of one of ops.
func (o *optimizer) has(ops ...bc.Op) bool {
	code := o.f.Code
	if len(ops) == 1 {
		op0 := ops[0]
		for i := range code {
			if code[i].Op == op0 {
				return true
			}
		}
		return false
	}
	if len(ops) == 2 {
		op0, op1 := ops[0], ops[1]
		for i := range code {
			if code[i].Op == op0 || code[i].Op == op1 {
				return true
			}
		}
		return false
	}
	for i := range code {
		for _, op := range ops {
			if code[i].Op == op {
				return true
			}
		}
	}
	return false
}

// copyProp replaces a read of a register that's a copy of another (MOV
// or MOVR d, s, neither written since) with a read of that one: the copy
// is then often dead. A reference is read borrowed, so reading s is
// reading d; s isn't written while the copy holds, so nothing changed it
// in place. Only single operands are replaced, and the block of a call
// of one argument to a function that isn't a mut fn: a block of more
// registers is a block, and a mut fn's receiver goes back into its
// register.
func (o *optimizer) copyProp() {
	f := o.f
	if !o.has(opMOV, opMOVR) {
		return
	}
	n := o.n
	nb := len(o.blocks)
	w := (n + 63) / 64
	code := f.Code
	if cap(o.copyCur) < n {
		o.copyCur = make([]int32, n)
	}
	cur := o.copyCur[:n]
	if cap(o.copyCurHas) < w {
		o.copyCurHas = make([]uint64, w)
	}
	curHas := regset(o.copyCurHas[:w])
	if cap(o.copySrcCnt) < n {
		o.copySrcCnt = make([]int32, n)
	}
	srcCnt := o.copySrcCnt[:n]

	killCopy := func(reg int, active *int) {
		if *active == 0 {
			return
		}
		if curHas.has(reg) {
			s := cur[reg]
			curHas.del(reg)
			srcCnt[s]--
			*active--
			if *active == 0 {
				return
			}
		}
		if srcCnt[reg] == 0 {
			return
		}
		w32 := int32(reg)
		for wi := 0; wi < w; wi++ {
			for m := curHas[wi]; m != 0; m &= m - 1 {
				r := wi*64 + bits.TrailingZeros64(m)
				if cur[r] == w32 {
					curHas[wi] &^= m & -m
					*active--
					srcCnt[reg]--
					if srcCnt[reg] == 0 {
						return
					}
				}
			}
		}
	}

	stepCopy := func(in *Instr, active *int) {
		if *active > 0 {
			info := &opInfos[in.Op]
			if info.unknown {
				clear(curHas)
				clear(srcCnt)
				*active = 0
			} else {
				if r := kill(in); r >= 0 {
					killCopy(r, active)
				}
				if info.maydef >= 0 {
					killCopy(int(in.Args[info.maydef]), active)
				}
				if info.inout >= 0 {
					killCopy(int(in.Args[info.inout]), active)
				}
				if info.blockWrites && !o.p.notMut(in) {
					if st, cnt := o.blockRange(in); cnt > 0 {
						for r := st; r < st+cnt; r++ {
							killCopy(r, active)
							if *active == 0 {
								break
							}
						}
					}
				}
			}
		}
		// MOV of a reference moves it (its owner changes, nothing
		// retained): not a copy.
		if (in.Op == opMOV && f.Kinds[in.Args[0]] != bc.KRef || in.Op == opMOVR) && in.Args[0] != in.Args[1] {
			s := in.Args[1]
			if curHas.has(int(s)) {
				s = cur[s]
			}
			d := in.Args[0]
			if s != d {
				if curHas.has(int(d)) {
					srcCnt[cur[d]]--
				} else {
					curHas.add(int(d))
					*active++
				}
				cur[d] = s
				srcCnt[s]++
			}
		}
	}

	rewriteCopy := func(ins *Instr, active int) {
		if active == 0 {
			return
		}
		if ins.Op == opMOV && f.Kinds[ins.Args[0]] == bc.KRef {
			return // a move's source is the owner it moves from
		}
		info := &opInfos[ins.Op]
		for k := uint8(0); k < info.nuses; k++ {
			j := info.uses[k]
			r := ins.Args[j]
			if r != bc.None && curHas.has(int(r)) {
				ins.Args[j] = cur[r]
				o.changed = true
			}
		}
		if (ins.Op == opCALL || ins.Op == opCALLI) && ins.Args[3] == 1 && o.p.notMut(ins) {
			if r := ins.Args[2]; curHas.has(int(r)) {
				ins.Args[2] = cur[r]
				o.changed = true
			}
		}
	}

	if nb == 1 {
		clear(curHas)
		clear(srcCnt)
		active := 0
		for i := range code {
			ins := &code[i]
			rewriteCopy(ins, active)
			stepCopy(ins, &active)
		}
		return
	}

	need := nb * n
	if cap(o.copySlab) < need {
		o.copySlab = make([]int32, need)
	}
	slab := o.copySlab[:need]
	needH := nb * w
	if cap(o.copyHasSlab) < needH {
		o.copyHasSlab = make([]uint64, needH)
	}
	hSlab := o.copyHasSlab[:needH]
	clear(hSlab[:w])

	if cap(o.flowHave) < nb {
		o.flowHave = make([]bool, nb)
	}
	have := o.flowHave[:nb]
	clear(have)
	have[0] = true
	if cap(o.flowQueued) < nb {
		o.flowQueued = make([]bool, nb)
	}
	queued := o.flowQueued[:nb]
	clear(queued)
	queued[0] = true
	work := append(o.flowWork[:0], 0)
	head := 0

	push := func(b int) {
		dst := slab[b*n : (b+1)*n]
		dh := regset(hSlab[b*w : (b+1)*w])
		if !have[b] {
			copy(dh, curHas)
			for wi := 0; wi < w; wi++ {
				for m := curHas[wi]; m != 0; m &= m - 1 {
					r := wi*64 + bits.TrailingZeros64(m)
					dst[r] = cur[r]
				}
			}
			have[b] = true
		} else {
			changed := false
			for wi := 0; wi < w; wi++ {
				dm := dh[wi]
				if dm == 0 {
					continue
				}
				both := dm & curHas[wi]
				if both != dm {
					dh[wi] = both
					changed = true
				}
				for m := both; m != 0; m &= m - 1 {
					r := wi*64 + bits.TrailingZeros64(m)
					if dst[r] != cur[r] {
						dh[wi] &^= m & -m
						changed = true
					}
				}
			}
			if !changed {
				return
			}
		}
		if !queued[b] {
			queued[b] = true
			work = append(work, b)
		}
	}

	loadBlock := func(b int) int {
		clear(srcCnt)
		if !have[b] {
			clear(curHas)
			return 0
		}
		src := slab[b*n : (b+1)*n]
		sh := regset(hSlab[b*w : (b+1)*w])
		copy(curHas, sh)
		active := 0
		for wi := 0; wi < w; wi++ {
			for m := sh[wi]; m != 0; m &= m - 1 {
				r := wi*64 + bits.TrailingZeros64(m)
				s := src[r]
				cur[r] = s
				srcCnt[s]++
				active++
			}
		}
		return active
	}

	for head < len(work) {
		b := work[head]
		head++
		queued[b] = false
		active := loadBlock(b)
		bl := &o.blocks[b]
		for i := bl.start; i < bl.end; i++ {
			if h := o.handlerOf[i]; h >= 0 && h < len(code) && opInfos[code[i].Op].throws {
				push(o.blockOf[h])
			}
			stepCopy(&code[i], &active)
		}
		for _, sb := range bl.succ() {
			push(sb)
		}
	}
	o.flowWork = work[:0]

	for b := range o.blocks {
		active := loadBlock(b)
		bl := &o.blocks[b]
		for i := bl.start; i < bl.end; i++ {
			ins := &code[i]
			rewriteCopy(ins, active)
			stepCopy(ins, &active)
		}
	}
}

// A konst is a scalar register's known value: an int's or a bool's, or
// a float's bits.
type konst struct {
	i int64
	f float64
}

// constants propagates the scalar registers' known values, folds what
// they compute (not what would throw: an overflow throws as it runs),
// decides branches on them, and gives the operations that take one an
// immediate (ADDIS and the jumps that compare with one, selectOps).
func (o *optimizer) constants() {
	f := o.f
	n := o.n
	nb := len(o.blocks)
	w := (n + 63) / 64
	code := f.Code

	if cap(o.constCurVal) < n {
		o.constCurVal = make([]konst, n)
	}
	curVal := o.constCurVal[:n]
	if cap(o.constCurHas) < w {
		o.constCurHas = make([]uint64, w)
	}
	curHas := regset(o.constCurHas[:w])

	if cap(o.konsts) < len(code) {
		o.konsts = make([][2]*konst, len(code))
	}
	o.konsts = o.konsts[:len(code)]
	clear(o.konsts)
	if cap(o.kslab) < 64 {
		o.kslab = make([]konst, 0, 64)
	}
	o.kslab = o.kslab[:0]

	stepConst := func(in *Instr, vals []konst, has regset) {
		v, ok := o.eval(in, vals, has)
		o.delWrites(in, has)
		if ok {
			r := int(in.Args[0])
			vals[r] = v
			has.add(r)
		}
	}

	visitAndStep := func(i int, vals []konst, has regset) {
		ins := &code[i]
		if taken, known := o.decided(ins, vals, has); known {
			if taken {
				l := ins.Args[opInfos[ins.Op].jump]
				*ins = Instr{Op: opJMP, Args: [5]int32{l}, Line: ins.Line}
				o.changed = true
				o.cfgDirty = true
			} else {
				o.nop(i)
			}
			// JMP and NOP write nothing and eval false.
			return
		}
		if v, ok := o.eval(ins, vals, has); ok {
			d := ins.Args[0]
			if ins.Op != opKSMALL && ins.Op != opKINT && ins.Op != opKFLOAT {
				*ins = o.load(d, v, ins.Line)
				o.changed = true
			}
			o.delWrites(ins, has)
			vals[d] = v
			has.add(int(d))
			return
		}
		if selectKonst[ins.Op] {
			var k [2]*konst
			for j := 1; j <= 2; j++ {
				r := ins.Args[j]
				if r != bc.None && f.Kinds[r] != bc.KRef && has.has(int(r)) {
					if len(o.kslab) == cap(o.kslab) {
						o.kslab = make([]konst, 0, 2*cap(o.kslab))
					}
					o.kslab = append(o.kslab, vals[r])
					k[j-1] = &o.kslab[len(o.kslab)-1]
				}
			}
			o.konsts[i] = k
		}
		o.delWrites(ins, has)
	}

	if nb == 1 {
		clear(curHas)
		for i := range code {
			visitAndStep(i, curVal, curHas)
		}
		return
	}

	needV := nb * n
	if cap(o.constValSlab) < needV {
		o.constValSlab = make([]konst, needV)
	}
	vSlab := o.constValSlab[:needV]
	needH := nb * w
	if cap(o.constHasSlab) < needH {
		o.constHasSlab = make([]uint64, needH)
	}
	hSlab := o.constHasSlab[:needH]
	clear(hSlab[:w])

	if cap(o.flowHave) < nb {
		o.flowHave = make([]bool, nb)
	}
	have := o.flowHave[:nb]
	clear(have)
	have[0] = true
	if cap(o.flowQueued) < nb {
		o.flowQueued = make([]bool, nb)
	}
	queued := o.flowQueued[:nb]
	clear(queued)
	queued[0] = true
	work := append(o.flowWork[:0], 0)
	head := 0

	push := func(b int) {
		dv := vSlab[b*n : (b+1)*n]
		dh := regset(hSlab[b*w : (b+1)*w])
		if !have[b] {
			copy(dh, curHas)
			// Only copy values for bits that are set.
			for wi := 0; wi < w; wi++ {
				for m := curHas[wi]; m != 0; m &= m - 1 {
					r := wi*64 + bits.TrailingZeros64(m)
					dv[r] = curVal[r]
				}
			}
			have[b] = true
		} else {
			changed := false
			for wi := 0; wi < w; wi++ {
				dm := dh[wi]
				if dm == 0 {
					continue
				}
				// Drop anything not in curHas first.
				both := dm & curHas[wi]
				if both != dm {
					dh[wi] = both
					changed = true
				}
				for m := both; m != 0; m &= m - 1 {
					bit := m & -m
					r := wi*64 + bits.TrailingZeros64(m)
					v, cv := dv[r], curVal[r]
					if cv != v && !(math.IsNaN(cv.f) && math.IsNaN(v.f)) {
						dh[wi] &^= bit
						changed = true
					}
				}
			}
			if !changed {
				return
			}
		}
		if !queued[b] {
			queued[b] = true
			work = append(work, b)
		}
	}

	for head < len(work) {
		b := work[head]
		head++
		queued[b] = false
		sv := vSlab[b*n : (b+1)*n]
		sh := regset(hSlab[b*w : (b+1)*w])
		copy(curHas, sh)
		for wi := 0; wi < w; wi++ {
			for m := sh[wi]; m != 0; m &= m - 1 {
				r := wi*64 + bits.TrailingZeros64(m)
				curVal[r] = sv[r]
			}
		}
		bl := &o.blocks[b]
		for i := bl.start; i < bl.end; i++ {
			if h := o.handlerOf[i]; h >= 0 && h < len(code) && opInfos[code[i].Op].throws {
				push(o.blockOf[h])
			}
			stepConst(&code[i], curVal, curHas)
		}
		for _, sb := range bl.succ() {
			push(sb)
		}
	}
	o.flowWork = work[:0]

	for b := range o.blocks {
		if !have[b] {
			clear(curHas)
		} else {
			sv := vSlab[b*n : (b+1)*n]
			sh := regset(hSlab[b*w : (b+1)*w])
			copy(curHas, sh)
			for wi := 0; wi < w; wi++ {
				for m := sh[wi]; m != 0; m &= m - 1 {
					r := wi*64 + bits.TrailingZeros64(m)
					curVal[r] = sv[r]
				}
			}
		}
		bl := &o.blocks[b]
		for i := bl.start; i < bl.end; i++ {
			visitAndStep(i, curVal, curHas)
		}
	}
}

// load is an instruction putting v in register d, of d's kind.
func (o *optimizer) load(d int32, v konst, line int32) Instr {
	if o.f.Kinds[d] == bc.KFloat {
		return Instr{Op: opKFLOAT, Args: [5]int32{d, int32(o.floatConst(v.f))}, Line: line}
	}
	if v.i >= math.MinInt16 && v.i <= math.MaxInt16 {
		return Instr{Op: opKSMALL, Args: [5]int32{d, int32(uint16(int16(v.i)))}, Line: line}
	}
	return Instr{Op: opKINT, Args: [5]int32{d, int32(o.intConst(v.i))}, Line: line}
}

func (o *optimizer) intConst(v int64) int {
	if i, ok := o.p.ints[v]; ok {
		return i
	}
	if o.parallel {
		for j, x := range o.localInts {
			if x == v {
				return -(j + 1)
			}
		}
		o.localInts = append(o.localInts, v)
		return -len(o.localInts)
	}
	m := o.p.Mod
	if o.p.ints == nil {
		o.p.initConstMaps()
		if i, ok := o.p.ints[v]; ok {
			return i
		}
	}
	m.Ints = append(m.Ints, v)
	o.p.ints[v] = len(m.Ints) - 1
	return len(m.Ints) - 1
}

func (o *optimizer) floatConst(v float64) int {
	b := math.Float64bits(v)
	if i, ok := o.p.floats[b]; ok {
		return i
	}
	if o.parallel {
		for j, x := range o.localFloats {
			if math.Float64bits(x) == b {
				return -(j + 1)
			}
		}
		o.localFloats = append(o.localFloats, v)
		return -len(o.localFloats)
	}
	m := o.p.Mod
	if o.p.floats == nil {
		o.p.initConstMaps()
		if i, ok := o.p.floats[b]; ok {
			return i
		}
	}
	m.Floats = append(m.Floats, v)
	o.p.floats[b] = len(m.Floats) - 1
	return len(m.Floats) - 1
}

// eval is the value in computes into its register (Args[0]), when its
// operands are known and it doesn't throw: what the VM's code for it
// computes, bit for bit.
func (o *optimizer) eval(in *Instr, vals []konst, has regset) (konst, bool) {
	a := in.Args
	if opInfos[in.Op].def != 0 || a[0] == bc.None || o.f.Kinds[a[0]] == bc.KRef {
		return konst{}, false
	}
	f := o.f
	get1 := func() (konst, bool) {
		r := a[1]
		if r == bc.None || int(r) >= o.n || f.Kinds[r] == bc.KRef || !has.has(int(r)) {
			return konst{}, false
		}
		return vals[r], true
	}
	get2 := func() (konst, konst, bool) {
		r1, r2 := a[1], a[2]
		if r1 == bc.None || r2 == bc.None || int(r1) >= o.n || int(r2) >= o.n ||
			f.Kinds[r1] == bc.KRef || f.Kinds[r2] == bc.KRef ||
			!has.has(int(r1)) || !has.has(int(r2)) {
			return konst{}, konst{}, false
		}
		return vals[r1], vals[r2], true
	}
	switch in.Op {
	case opKSMALL:
		return konst{i: int64(int16(a[1]))}, true
	case opKINT:
		if a[1] < 0 {
			return konst{i: o.localInts[-a[1]-1]}, true
		}
		return konst{i: o.p.Mod.Ints[a[1]]}, true
	case opKFLOAT:
		if a[1] < 0 {
			return konst{f: o.localFloats[-a[1]-1]}, true
		}
		return konst{f: o.p.Mod.Floats[a[1]]}, true
	case opMOV:
		return get1()
	case opADDI:
		x, y, ok := get2()
		if !ok {
			return konst{}, false
		}
		r := x.i + y.i
		of := (x.i >= 0) == (y.i >= 0) && (r >= 0) != (x.i >= 0)
		return konst{i: r}, !of
	case opSUBI:
		x, y, ok := get2()
		if !ok {
			return konst{}, false
		}
		r := x.i - y.i
		of := (x.i >= 0) != (y.i >= 0) && (r >= 0) != (x.i >= 0)
		return konst{i: r}, !of
	case opMULI:
		x, y, ok := get2()
		if !ok {
			return konst{}, false
		}
		r := x.i * y.i
		of := x.i != 0 && (r/x.i != y.i || x.i == -1 && y.i == math.MinInt64 || y.i == -1 && x.i == math.MinInt64)
		return konst{i: r}, !of
	case opDIVI, opMODI:
		x, y, ok := get2()
		if !ok || y.i == 0 || y.i == -1 && x.i == math.MinInt64 && in.Op == opDIVI {
			return konst{}, false
		}
		if y.i == -1 {
			if in.Op == opMODI {
				return konst{}, true
			}
			return konst{i: -x.i}, true
		}
		if in.Op == opDIVI {
			return konst{i: x.i / y.i}, true
		}
		return konst{i: x.i % y.i}, true
	case opNEGI:
		x, ok := get1()
		return konst{i: -x.i}, ok && x.i != math.MinInt64
	case opWADDI:
		x, y, ok := get2()
		return konst{i: x.i + y.i}, ok
	case opWSUBI:
		x, y, ok := get2()
		return konst{i: x.i - y.i}, ok
	case opWMULI:
		x, y, ok := get2()
		return konst{i: x.i * y.i}, ok
	case opBAND:
		x, y, ok := get2()
		return konst{i: x.i & y.i}, ok
	case opBOR:
		x, y, ok := get2()
		return konst{i: x.i | y.i}, ok
	case opBXOR:
		x, y, ok := get2()
		return konst{i: x.i ^ y.i}, ok
	case opEQI:
		x, y, ok := get2()
		if !ok {
			return konst{}, false
		}
		if x.i == y.i {
			return konst{i: 1}, true
		}
		return konst{}, true
	case opNEI:
		x, y, ok := get2()
		if !ok {
			return konst{}, false
		}
		if x.i != y.i {
			return konst{i: 1}, true
		}
		return konst{}, true
	case opLTI:
		x, y, ok := get2()
		if !ok {
			return konst{}, false
		}
		if x.i < y.i {
			return konst{i: 1}, true
		}
		return konst{}, true
	case opLEI:
		x, y, ok := get2()
		if !ok {
			return konst{}, false
		}
		if x.i <= y.i {
			return konst{i: 1}, true
		}
		return konst{}, true
	case opADDIK:
		x, ok := get1()
		return konst{i: x.i + int64(int16(a[2]))}, ok
	case opADDIS:
		x, ok := get1()
		if !ok {
			return konst{}, false
		}
		k := int64(int16(a[2]))
		r := x.i + k
		return konst{i: r}, !((x.i >= 0) == (k >= 0) && (r >= 0) != (x.i >= 0))
	case opSUBIS:
		x, ok := get1()
		if !ok {
			return konst{}, false
		}
		k := int64(int16(a[2]))
		r := x.i - k
		return konst{i: r}, !((x.i >= 0) != (k >= 0) && (r >= 0) != (x.i >= 0))
	case opMULIS:
		x, ok := get1()
		if !ok {
			return konst{}, false
		}
		k := int64(int16(a[2]))
		r := x.i * k
		return konst{i: r}, x.i == 0 || r/x.i == k && !(k == -1 && x.i == math.MinInt64)
	case opDIVIK:
		x, ok := get1()
		if !ok {
			return konst{}, false
		}
		var k int64
		if a[2] < 0 {
			k = o.localInts[-a[2]-1]
		} else {
			k = o.p.Mod.Ints[a[2]]
		}
		return konst{i: x.i / k}, true
	case opMODIK:
		x, ok := get1()
		if !ok {
			return konst{}, false
		}
		var k int64
		if a[2] < 0 {
			k = o.localInts[-a[2]-1]
		} else {
			k = o.p.Mod.Ints[a[2]]
		}
		return konst{i: x.i % k}, true
	case opDIVIS:
		x, ok := get1()
		if !ok {
			return konst{}, false
		}
		return konst{i: x.i / int64(int16(a[2]))}, true
	case opMODIS:
		x, ok := get1()
		if !ok {
			return konst{}, false
		}
		return konst{i: x.i % int64(int16(a[2]))}, true
	case opBNOT:
		x, ok := get1()
		return konst{i: ^x.i}, ok
	case opNOT:
		x, ok := get1()
		if !ok {
			return konst{}, false
		}
		if x.i == 0 {
			return konst{i: 1}, true
		}
		return konst{}, true
	case opSHL, opSHR:
		x, y, ok := get2()
		if !ok || y.i < 0 {
			return konst{}, false
		}
		if in.Op == opSHR {
			if y.i >= 64 {
				if x.i < 0 {
					return konst{i: -1}, true
				}
				return konst{}, true
			}
			return konst{i: x.i >> uint(y.i)}, true
		}
		if y.i >= 64 {
			return konst{}, true
		}
		return konst{i: int64(uint64(x.i) << uint(y.i))}, true
	case opADDF:
		x, y, ok := get2()
		return konst{f: x.f + y.f}, ok
	case opSUBF:
		x, y, ok := get2()
		return konst{f: x.f - y.f}, ok
	case opMULF:
		x, y, ok := get2()
		return konst{f: x.f * y.f}, ok
	case opDIVF:
		x, y, ok := get2()
		return konst{f: x.f / y.f}, ok
	case opEQF:
		x, y, ok := get2()
		if !ok {
			return konst{}, false
		}
		if x.f == y.f {
			return konst{i: 1}, true
		}
		return konst{}, true
	case opNEF:
		x, y, ok := get2()
		if !ok {
			return konst{}, false
		}
		if x.f != y.f {
			return konst{i: 1}, true
		}
		return konst{}, true
	case opLTF:
		x, y, ok := get2()
		if !ok {
			return konst{}, false
		}
		if x.f < y.f {
			return konst{i: 1}, true
		}
		return konst{}, true
	case opLEF:
		x, y, ok := get2()
		if !ok {
			return konst{}, false
		}
		if x.f <= y.f {
			return konst{i: 1}, true
		}
		return konst{}, true
	case opNEGF:
		x, ok := get1()
		return konst{f: -x.f}, ok
	case opI2F:
		x, ok := get1()
		return konst{f: float64(x.i)}, ok
	case opADDN, opSUBN, opMULN, opDIVN, opMODN, opPOWN, opPOWI, opSHLN, opSHRN, opLTU, opLEU:
		x, y, ok := get2()
		if !ok {
			return konst{}, false
		}
		t := int(a[3])
		if in.Op == opPOWI {
			t = 0x33
		}
		r, ok := sizedEval(in.Op, x.i, y.i, t)
		return konst{i: r}, ok
	case opNEGN, opWRAP, opCONVN, opCLAMPN:
		x, ok := get1()
		if !ok {
			return konst{}, false
		}
		r, ok := sizedEval(in.Op, x.i, 0, int(a[2]))
		return konst{i: r}, ok
	case opU2F:
		x, ok := get1()
		return konst{f: float64(uint64(x.i))}, ok
	case opF2I:
		x, ok := get1()
		if !ok {
			return konst{}, false
		}
		d := x.f
		switch {
		case d != d:
			return konst{}, true
		case d >= 9.2233720368547758e18:
			return konst{i: math.MaxInt64}, true
		case d <= -9.2233720368547758e18:
			return konst{i: math.MinInt64}, true
		}
		return konst{i: int64(d)}, true
	}
	return konst{}, false
}

// decided reports whether a conditional jump's operands are known, and
// then whether it's taken.
func (o *optimizer) decided(in *Instr, vals []konst, has regset) (taken, known bool) {
	if !isCondJump[in.Op] {
		return false, false
	}
	r0 := in.Args[0]
	if r0 == bc.None || o.f.Kinds[r0] == bc.KRef || !has.has(int(r0)) {
		return false, false
	}
	x := vals[r0].i
	switch in.Op {
	case opJT:
		return x != 0, true
	case opJF:
		return x == 0, true
	case opJLTI, opJLEI, opJEQI, opJNEI:
		r1 := in.Args[1]
		if r1 == bc.None || o.f.Kinds[r1] == bc.KRef || !has.has(int(r1)) {
			return false, false
		}
		y := vals[r1].i
		switch in.Op {
		case opJLTI:
			return x < y, true
		case opJLEI:
			return x <= y, true
		case opJEQI:
			return x == y, true
		}
		return x != y, true
	case opJLTIS:
		return x < int64(int16(in.Args[1])), true
	case opJLEIS:
		return x <= int64(int16(in.Args[1])), true
	case opJGTIS:
		return x > int64(int16(in.Args[1])), true
	case opJGEIS:
		return x >= int64(int16(in.Args[1])), true
	case opJEQIS:
		return x == int64(int16(in.Args[1])), true
	case opJNEIS:
		return x != int64(int16(in.Args[1])), true
	}
	return false, false
}

// ---------------------------------------------------------------------
// Instruction selection

func fits16(v int64) bool { return v >= math.MinInt16 && v <= math.MaxInt16 }

// fusedJump is the jump a comparison cmp of x and y (kx, ky: their
// values when known) and the jump on its result jt (JT, or JF) come to.
func fusedJump(cmp bc.Op, jt bool, x, y int32, kx, ky *konst) (bc.Op, int32, int32, bool) {
	// The comparison the jump is taken on: x op y.
	opn := cmp
	if !jt {
		switch cmp {
		case opLTI: // !(x < y): y <= x
			opn, x, y, kx, ky = opLEI, y, x, ky, kx
		case opLEI:
			opn, x, y, kx, ky = opLTI, y, x, ky, kx
		case opEQI:
			opn = opNEI
		case opNEI:
			opn = opEQI
		}
	}
	if ky != nil && fits16(ky.i) {
		imm := int32(uint16(int16(ky.i)))
		switch opn {
		case opLTI:
			return opJLTIS, x, imm, true
		case opLEI:
			return opJLEIS, x, imm, true
		case opEQI:
			return opJEQIS, x, imm, true
		default:
			return opJNEIS, x, imm, true
		}
	}
	if kx != nil && fits16(kx.i) {
		imm := int32(uint16(int16(kx.i)))
		// k op y: y op' k.
		switch opn {
		case opLTI:
			return opJGTIS, y, imm, true
		case opLEI:
			return opJGEIS, y, imm, true
		case opEQI:
			return opJEQIS, y, imm, true
		default:
			return opJNEIS, y, imm, true
		}
	}
	switch opn {
	case opLTI:
		return opJLTI, x, y, false
	case opLEI:
		return opJLEI, x, y, false
	case opEQI:
		return opJEQI, x, y, false
	default:
		return opJNEI, x, y, false
	}
}

// selectOps gives an int operation with a known operand that fits in 16
// bits its immediate form, and fuses a comparison into the jump on it
// when nothing else reads its result.
func (o *optimizer) selectOps() {
	f := o.f
	code := f.Code
	if len(o.konsts) != len(code) {
		return
	}
	// What a comparison or a NOT may fuse into: liveness says, and only
	// then is it worked out.
	fusable := false
	hasCandidate := false
	for i := range code {
		op := code[i].Op
		if selectKonst[op] && (o.konsts[i][0] != nil || o.konsts[i][1] != nil) {
			hasCandidate = true
		}
		if i+1 < len(code) && !fusable {
			switch op {
			case opEQI, opNEI, opLTI, opLEI, opNOT:
				nx := o.next(i + 1)
				if nx < len(code) && (code[nx].Op == opJT || code[nx].Op == opJF) {
					fusable = true
					hasCandidate = true
				}
			}
		}
	}
	if !hasCandidate {
		o.konsts = o.konsts[:0]
		return
	}
	var targeted []bool
	var deadJump []bool
	if fusable {
		targeted = o.targets()
		live := o.liveness()
		if cap(o.deadJumps) < len(code) {
			o.deadJumps = make([]bool, len(code))
		}
		deadJump = o.deadJumps[:len(code)]
		clear(deadJump)
		w := (o.n + 63) / 64
		if cap(o.liveTmp) < w {
			o.liveTmp = make([]uint64, w)
		}
		cur := regset(o.liveTmp[:w])
		for b := range o.blocks {
			o.liveOut(live, b, cur)
			bl := &o.blocks[b]
			for i := bl.end - 1; i >= bl.start; i-- {
				c := &code[i]
				if c.Op == opJT || c.Op == opJF {
					deadJump[i] = !cur.has(int(c.Args[0]))
				}
				if r := kill(c); r >= 0 {
					cur.del(r)
				}
				o.addReads(c, cur)
				o.throwLive(i, live, cur)
			}
		}
	}
	for i := range code {
		in := &code[i]
		k := o.konsts[i]
		switch in.Op {
		case opADDI, opMULI:
			// Commutative: the known one either side.
			if k[1] == nil && k[0] != nil {
				in.Args[1], in.Args[2] = in.Args[2], in.Args[1]
				k[0], k[1] = k[1], k[0]
			}
			if k[1] != nil && fits16(k[1].i) {
				if in.Op == opADDI {
					in.Op = opADDIS
				} else {
					in.Op = opMULIS
				}
				in.Args[2] = int32(uint16(int16(k[1].i)))
				o.changed = true
			}
		case opSUBI:
			if k[1] != nil && fits16(k[1].i) {
				in.Op = opSUBIS
				in.Args[2] = int32(uint16(int16(k[1].i)))
				o.changed = true
			}
		case opDIVI, opMODI:
			if k[1] != nil && k[1].i != 0 && k[1].i != -1 {
				if fits16(k[1].i) {
					if in.Op == opDIVI {
						in.Op = opDIVIS
					} else {
						in.Op = opMODIS
					}
					in.Args[2] = int32(uint16(int16(k[1].i)))
				} else {
					// The divisor a constant of the pool's: no load before
					// it, and a literal in the C (a multiply, not a divide).
					if in.Op == opDIVI {
						in.Op = opDIVIK
					} else {
						in.Op = opMODIK
					}
					in.Args[2] = int32(o.intConst(k[1].i))
				}
				o.changed = true
			}
		case opWADDI, opWSUBI:
			if in.Op == opWADDI && k[1] == nil && k[0] != nil {
				in.Args[1], in.Args[2] = in.Args[2], in.Args[1]
				k[0], k[1] = k[1], k[0]
			}
			if k[1] != nil {
				v := k[1].i
				if in.Op == opWSUBI {
					v = -v
				}
				if fits16(v) && !(in.Op == opWSUBI && k[1].i == math.MinInt64) {
					in.Op = opADDIK
					in.Args[2] = int32(uint16(int16(v)))
					o.changed = true
				}
			}
		case opNOT:
			if !fusable {
				break
			}
			// NOT c, x; JT c: JF x.
			j := o.next(i + 1)
			if j >= len(code) || targeted[j] {
				break
			}
			jop := code[j].Op
			c := in.Args[0]
			if (jop != opJT && jop != opJF) || code[j].Args[0] != c || !deadJump[j] {
				break
			}
			code[j].Op = inverseOp[jop]
			code[j].Args[0] = in.Args[1]
			o.nop(i)
		case opEQI, opNEI, opLTI, opLEI:
			if !fusable {
				break
			}
			j := o.next(i + 1)
			if j >= len(code) || targeted[j] {
				break
			}
			jop := code[j].Op
			c := in.Args[0]
			if (jop != opJT && jop != opJF) || code[j].Args[0] != c || !deadJump[j] {
				break
			}
			fop, x, y, _ := fusedJump(in.Op, jop == opJT, in.Args[1], in.Args[2], k[0], k[1])
			l := code[j].Args[1]
			code[j] = Instr{Op: fop, Args: [5]int32{x, y, l}, Line: code[j].Line}
			o.nop(i)
		}
	}
	o.konsts = o.konsts[:0]
}

// ---------------------------------------------------------------------
// Copies folded into what they copy, dead code

// coalesce folds a copy of a register just written into the write:
// "OP t, ...; MOV d, t" is "OP d, ..." when nothing reads t after. A
// reference is folded only when t held none before (so no value is kept
// that the lowering let go of).
func (o *optimizer) coalesce() {
	f := o.f
	if !o.has(opMOV, opMOVR) {
		return
	}
	code := f.Code
	targeted := o.targets()
	live := o.liveness()
	none := o.noneBefore()
	w := (o.n + 63) / 64
	if cap(o.liveTmp) < w {
		o.liveTmp = make([]uint64, w)
	}
	cur := regset(o.liveTmp[:w])
	for b := range o.blocks {
		o.liveOut(live, b, cur)
		bl := &o.blocks[b]
		for i := bl.end - 1; i >= bl.start; i-- {
			in := &code[i]
			if (in.Op == opMOV || in.Op == opMOVR) && !targeted[i] {
				d, t := int(in.Args[0]), int(in.Args[1])
				if d != t && !cur.has(t) && !(in.Op == opMOV && f.Kinds[t] == bc.KRef) {
					// The write of t this copies, earlier in the block: what's
					// between mustn't read or write d or t, nor throw to a
					// handler that reads d (which would then see it written).
					j := i - 1
					ok := true
					for ; j >= bl.start; j-- {
						c := &code[j]
						if c.Op == opNOP {
							continue
						}
						if kill(c) == t || c.Op == opMGETJ && int(c.Args[0]) == t {
							break
						}
						if o.readsReg(c, d) || o.writesReg(c, d) || o.readsReg(c, t) || o.writesReg(c, t) {
							ok = false
							break
						}
						if h := o.handlerOf[j]; h >= 0 && opInfos[c.Op].throws && live[o.blockOf[h]].has(d) {
							ok = false
							break
						}
					}
					if ok && j >= bl.start {
						wr := &code[j]
						info := &opInfos[wr.Op]
						def := info.def
						if def < 0 && wr.Op == opMGETJ {
							def = info.maydef
						}
						if def >= 0 && int(wr.Args[def]) == t &&
							(!o.readsReg(wr, d) || info.alias) &&
							!o.writesReg(wr, d) &&
							(f.Kinds[t] != bc.KRef || (none.has(j, t) && o.releasedNext(i, t, d))) {
							wr.Args[def] = int32(d)
							o.nop(i)
						}
					}
				}
			}
			// Update cur for walkBack (note: if in was NOP'd, kill is -1 and reads/throws nothing).
			if r := kill(in); r >= 0 {
				cur.del(r)
			}
			o.addReads(in, cur)
			o.throwLive(i, live, cur)
		}
	}
}

// releasedNext reports whether t, copied into d at instruction i, is
// let go of (CLR, or written) later in the block, before d is written
// and with t not read: then d holds the value at least as long as t did,
// and t's write folded into d keeps it exactly as long. (The run time's
// cursors borrow what they read: a value must never be let go of sooner
// than the lowering lets it go.)
func (o *optimizer) releasedNext(i, t, d int) bool {
	code := o.f.Code
	end := o.blocks[o.blockOf[i]].end
	for k := i + 1; k < end; k++ {
		c := &code[k]
		if c.Op == opNOP {
			continue
		}
		if o.readsReg(c, t) || o.writesReg(c, d) || opInfos[c.Op].throws {
			return false
		}
		if o.writesReg(c, t) {
			return kill(c) == t
		}
	}
	return false
}

// deadCode deletes what computes a value nothing reads: a scalar's, or
// a new value (a struct, an array...) into a reference register that
// held none: nothing reads it, so nothing borrows it, and nothing held
// is let go. A copy of a reference stays: the copy may be what keeps
// the value alive for what borrowed it. It also deletes copies of a
// register into itself, and CLR of one known none.
func (o *optimizer) deadCode() {
	f := o.f
	code := f.Code
	live := o.liveness()
	var none noneSets
	haveNone := false
	getNone := func() *noneSets {
		if !haveNone {
			none = o.noneBefore()
			haveNone = true
		}
		return &none
	}
	w := (o.n + 63) / 64
	if cap(o.liveTmp) < w {
		o.liveTmp = make([]uint64, w)
	}
	cur := regset(o.liveTmp[:w])
	for b := range o.blocks {
		o.liveOut(live, b, cur)
		bl := &o.blocks[b]
		for i := bl.end - 1; i >= bl.start; i-- {
			in := &code[i]
			info := &opInfos[in.Op]
			dead := false
			switch {
			case (in.Op == opMOV || in.Op == opMOVR) && in.Args[0] == in.Args[1]:
				dead = true
			case in.Op == opCLR || in.Op == opKNONE:
				dead = getNone().has(i, int(in.Args[0]))
			case info.pure && !info.throws:
				if d := kill(in); d >= 0 && !cur.has(d) {
					dead = f.Kinds[d] != bc.KRef || (freshOp[in.Op] && getNone().has(i, d))
				}
			}
			if dead {
				o.nop(i)
				continue
			}
			if r := kill(in); r >= 0 {
				cur.del(r)
			}
			o.addReads(in, cur)
			o.throwLive(i, live, cur)
		}
	}
}

// copyPairs deletes a copy of a reference that nothing reads before it's
// let go of: "MOVR d, s ... CLR d", s not written between (so s holds
// the value as long as d did) and d none before (so nothing of d's is
// kept longer). An argument's copy, a let's of a value another register
// holds, often comes to that once their reads read the original.
func (o *optimizer) copyPairs() {
	f := o.f
	if !o.has(opMOVR) {
		return
	}
	code := f.Code
	live := o.liveness()
	none := o.noneBefore()
	for i := range code {
		in := &code[i]
		if in.Op != opMOVR || in.Args[0] == in.Args[1] {
			continue
		}
		d, s := int(in.Args[0]), int(in.Args[1])
		if !none.has(i, d) {
			continue
		}
		end := o.blocks[o.blockOf[i]].end
		k := i + 1
		for ; k < end; k++ {
			c := &code[k]
			if c.Op == opNOP {
				continue
			}
			if (c.Op == opCLR || c.Op == opKNONE) && int(c.Args[0]) == d {
				o.nop(i)
				o.nop(k)
				break
			}
			if o.readsReg(c, d) || o.writesReg(c, d) || o.writesReg(c, s) {
				break
			}
			if h := o.handlerOf[k]; h >= 0 && opInfos[c.Op].throws && live[o.blockOf[h]].has(d) {
				break
			}
		}
		if k == end && o.unreadAcross(i, d, s) {
			// Let go of in other blocks (an inlined call's argument,
			// cleared after its body): the copy goes, its clears clear
			// none.
			o.nop(i)
		}
	}
}

// unreadAcross reports whether nothing reads d on the ways on from i
// (after it) before d is written again, nor writes s there (so s holds
// d's value as long as d would have).
func (o *optimizer) unreadAcross(i, d, s int) bool {
	code := o.f.Code
	nb := len(o.blocks)
	if cap(o.flowHave) < nb {
		o.flowHave = make([]bool, nb)
	}
	seen := o.flowHave[:nb]
	clear(seen)
	type span struct{ b, from int }
	var stackBuf [16]span
	work := append(stackBuf[:0], span{o.blockOf[i], i + 1})
	for len(work) > 0 {
		sp := work[len(work)-1]
		work = work[:len(work)-1]
		bl := &o.blocks[sp.b]
		killed := false
		for k := sp.from; k < bl.end; k++ {
			c := &code[k]
			if opInfos[c.Op].unknown || o.readsReg(c, d) || o.writesReg(c, s) {
				return false
			}
			if o.writesReg(c, d) {
				killed = true
				break
			}
		}
		for _, b := range o.blockExc(sp.b) {
			if !seen[b] {
				seen[b] = true
				work = append(work, span{b, o.blocks[b].start})
			}
		}
		if !killed {
			for _, b := range bl.succ() {
				if !seen[b] {
					seen[b] = true
					work = append(work, span{b, o.blocks[b].start})
				}
			}
		}
	}
	return true
}

// compactRegs renumbers the registers the code still names into as few
// as there are, in order (so a block of them stays one), parameters
// first: a frame's registers are cleared as it's entered and its
// references let go of as it's left, the fewer the cheaper.
func (o *optimizer) compactRegs() {
	f := o.f
	used := make([]bool, o.n)
	for r := 0; r < f.NParams && r < o.n; r++ {
		used[r] = true
	}
	for i := range f.Code {
		in := &f.Code[i]
		for j, kind := range bc.Ops[in.Op].Operands {
			if kind == bc.Reg && in.Args[j] != bc.None {
				r := int(in.Args[j])
				if r >= 0 && r < o.n {
					used[r] = true
				}
			}
		}
		if opInfos[in.Op].block >= 0 {
			if s, n := o.blockRange(in); n > 0 {
				if opInfos[in.Op].blockKind == blockRest {
					for r := s; r < o.n; r++ {
						used[r] = true
					}
				} else {
					for r := s; r < s+n; r++ {
						used[r] = true
					}
				}
			}
		}
	}
	to := make([]int32, o.n)
	var kinds []bc.Kind
	for r := 0; r < o.n; r++ {
		if used[r] {
			to[r] = int32(len(kinds))
			kinds = append(kinds, f.Kinds[r])
		} else {
			to[r] = -1
		}
	}
	if len(kinds) == o.n {
		return
	}
	for i := range f.Code {
		in := &f.Code[i]
		for j, kind := range bc.Ops[in.Op].Operands {
			if kind != bc.Reg || in.Args[j] == bc.None {
				continue
			}
			r := in.Args[j]
			if r >= 0 && int(r) < o.n && to[r] >= 0 {
				in.Args[j] = to[r]
			} else {
				in.Args[j] = 0 // an empty block's base: never read
			}
		}
	}
	f.Kinds = kinds
	o.n = len(kinds)
	o.changed = true
}

// cse replaces a scalar computed again in a block, from registers not
// written since, with a copy of the first result (copyProp then reads
// that): b.vx * b.vx reads the field once.
func (o *optimizer) cse() {
	f := o.f
	code := f.Code
	invalidate := func(seen map[cseKey]int32, w int) {
		for k, e := range seen {
			if int(e) == w {
				delete(seen, k)
				continue
			}
			ops := bc.Ops[k.op].Operands
			for j := 0; j < len(ops)-1; j++ {
				if ops[j+1] == bc.Reg && int(k.args[j]) == w {
					delete(seen, k)
					break
				}
			}
		}
	}
	for b := range o.blocks {
		bl := &o.blocks[b]
		if bl.end-bl.start < 2 {
			continue
		}
		if o.cseSeen == nil {
			o.cseSeen = make(map[cseKey]int32, 16)
		} else {
			clear(o.cseSeen)
		}
		seen := o.cseSeen
		for i := bl.start; i < bl.end; i++ {
			in := &code[i]
			d := kill(in)
			if len(seen) > 0 && cseOpTable[in.Op] && d >= 0 && f.Kinds[d] != bc.KRef && opInfos[in.Op].block < 0 {
				var k cseKey
				k.op = in.Op
				k.args = [4]int32{in.Args[1], in.Args[2], in.Args[3], in.Args[4]}
				if e, ok := seen[k]; ok && int(e) != d && f.Kinds[e] == f.Kinds[d] {
					*in = Instr{Op: opMOV, Args: [5]int32{int32(d), e}, Line: in.Line}
					o.changed = true
				}
			}
			// What it writes invalidates what read or held it.
			if len(seen) > 0 {
				info := &opInfos[in.Op]
				if info.unknown {
					clear(seen)
				} else {
					if d >= 0 {
						invalidate(seen, d)
					}
					if info.maydef >= 0 && len(seen) > 0 {
						invalidate(seen, int(in.Args[info.maydef]))
					}
					if info.inout >= 0 && len(seen) > 0 {
						invalidate(seen, int(in.Args[info.inout]))
					}
					if info.blockWrites && len(seen) > 0 && !o.p.notMut(in) {
						if st, cnt := o.blockRange(in); cnt > 0 {
							for r := st; r < st+cnt && len(seen) > 0; r++ {
								invalidate(seen, r)
							}
						}
					}
				}
			}
			if in.Op != opMOV && cseOpTable[in.Op] && d >= 0 && f.Kinds[d] != bc.KRef && !o.readsReg(in, d) {
				var k cseKey
				k.op = in.Op
				k.args = [4]int32{in.Args[1], in.Args[2], in.Args[3], in.Args[4]}
				seen[k] = int32(d)
			}
		}
	}
}
