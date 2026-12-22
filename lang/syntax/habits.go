package syntax

import "github.com/egoist/asuka/lang/diag"

// What other languages write where Asuka has another way: said by name,
// with Asuka's, in place of "expected …, found …". Each is an error
// already (none of these is a keyword: a name here can't be followed by
// what follows theirs), so naming one takes nothing from a program that
// compiles. Where it can, the parser goes on with what was meant, so one
// habit is one error and not a file of them. The checker's half, for
// names, types, props and methods, is lang/check/habits.go.

// declWords are other languages' words that start a declaration, the
// token each is read as, and what to write.
var declWords = map[string]struct {
	tok  Token
	help string
}{
	"const":    {LET, "there's no const: write let (a component's value that changes is state count = 0)"},
	"val":      {LET, "there's no val: write let (a component's value that changes is state count = 0)"},
	"function": {FN, "there's no function: write fn add(a: int, b: int) -> int { … }"},
	"func":     {FN, "there's no func: write fn"},
	"fun":      {FN, "there's no fun: write fn"},
	"def":      {FN, "there's no def: write fn"},
	"class":    {STRUCT, "there's no class: write struct for a value with fields and methods, or store for state several components share"},
}

// declHabit reads another language's word for a declaration as Asuka's,
// having said so: at the word, when a name is after it.
func (p *parser) declHabit() {
	if p.tok != IDENT || p.i+1 >= len(p.toks) {
		return
	}
	if (p.lit == "export" || p.lit == "public") && !p.parenAfter() {
		if next := p.peek(1); next == IDENT || next.IsKeyword() {
			p.error(p.pos, diag.SyntaxError, "there's no "+p.lit+": write pub")
			p.tok = PUB
			p.toks[p.i].tok = PUB
		}
		return
	}
	if w, ok := declWords[p.lit]; ok && isIdentTok(p.peek(1)) {
		p.error(p.pos, diag.SyntaxError, w.help)
		p.tok = w.tok
		p.toks[p.i].tok = w.tok
	}
}

func (p *parser) parenAfter() bool { return p.peek(1) == LPAREN }

// itemHabit reports an item of a block written another language's way
// that nothing can be read as, and skips it: false when there's none.
func (p *parser) itemHabit() bool {
	next := p.peek(1)
	switch {
	case p.tok == IDENT && (p.lit == "const" || p.lit == "val") && next == LBRACK && p.toks[p.i+1].pos > p.pos+Pos(len(p.lit)):
		// const [count, setCount] = useState(0)
		p.error(p.pos, diag.SyntaxError, "there's no const [value, setValue]: state is declared state count = 0, read as count and written count = 1")
	case p.tok == IDENT && p.lit == "switch" && (isIdentTok(next) || next == LPAREN && p.blockAfterParens()):
		p.error(p.pos, diag.SyntaxError, "there's no switch: write match x { .ready => …; _ => … }")
	case p.tok == FOR && next == LPAREN && p.cFor():
		p.error(p.pos, diag.SyntaxError, "there's no for (…; …; …): write for i in 0..<n { … }, or for x in xs { … }")
	default:
		return false
	}
	p.sync()
	return true
}

// blockAfterParens reports whether the ( after this token closes before
// a {.
func (p *parser) blockAfterParens() bool {
	depth := 0
	for i := p.i + 1; i < len(p.toks); i++ {
		switch p.toks[i].tok {
		case LPAREN:
			depth++
		case RPAREN:
			if depth--; depth == 0 {
				return i+1 < len(p.toks) && p.toks[i+1].tok == LBRACE
			}
		case EOF, LBRACE:
			return false
		}
	}
	return false
}

// cFor reports whether the for here is C's or JavaScript's: for (let i =
// 0; …), for (const x of xs), for (i = 0; …). for (i, x) in xs is
// Asuka's.
func (p *parser) cFor() bool {
	if p.i+2 >= len(p.toks) {
		return false
	}
	switch t := p.toks[p.i+2]; {
	case t.tok == LET || t.tok == VAR:
		return true
	case t.tok == IDENT && t.lit == "const":
		return true
	case t.tok == IDENT:
		n := p.toks[p.i+3]
		return n.tok == ASSIGN || n.tok == IDENT && n.lit == "of"
	}
	return false
}

// stateWrapper reads SwiftUI's @State var x = 0 as state x = 0, having
// said so: at the @.
func (p *parser) stateWrapper() bool {
	if p.tok != AT || p.i+2 >= len(p.toks) || p.toks[p.i+1].tok != IDENT {
		return false
	}
	name := p.toks[p.i+1].lit
	switch name {
	case "State", "StateObject", "ObservedObject", "Published", "Binding":
	default:
		return false
	}
	i := p.i + 2
	if p.toks[i].tok == IDENT && p.toks[i].lit == "private" {
		i++
	}
	if p.toks[i].tok != VAR {
		return false
	}
	p.error(p.pos, diag.SyntaxError, "there's no @"+name+": a component's state is state count = 0, and bind text: draft binds a view to it")
	for p.i < i {
		p.next()
	}
	p.tok = STATE
	p.toks[p.i].tok = STATE
	return true
}

// importHabit reports JavaScript's import x from "y" and import { x }
// from "y", and skips it: at import.
func (p *parser) importHabit() bool {
	next := p.peek(1)
	from := next == LBRACE || next == MUL || next == STRING
	if next == IDENT && p.i+2 < len(p.toks) {
		t := p.toks[p.i+2]
		from = t.tok == COMMA || t.tok == IDENT && t.lit == "from"
	}
	if !from {
		return false
	}
	p.error(p.pos, diag.SyntaxError, `there's no import … from "…": import a package by its path, import std/json, or some of its names, import ./model.{Message}`)
	p.sync()
	return true
}

// unaryWord reads not x as !x, and new Foo() as Foo(), having said so:
// at the word.
func (p *parser) unaryWord() {
	if p.lit != "not" && p.lit != "new" || !isIdentTok(p.peek(1)) && (p.lit == "new" || p.peek(1) != TRUE && p.peek(1) != FALSE) {
		return
	}
	if p.lit == "new" {
		p.error(p.pos, diag.SyntaxError, "there's no new: a value is made by its type's name, Point(x: 1, y: 2)")
		p.next()
		return
	}
	p.error(p.pos, diag.NoSuchOperator, "there's no not operator: write !x")
	p.tok = NOT
	p.toks[p.i].tok = NOT
}

// wordOp reads and and or between two values as && and ||, having said
// so.
func (p *parser) wordOp() Token {
	op := ILLEGAL
	switch {
	case p.tok != IDENT:
		return ILLEGAL
	case p.lit == "and":
		op = LAND
	case p.lit == "or":
		op = LOR
	default:
		return ILLEGAL
	}
	switch p.peek(1) {
	case NEWLINE, SEMICOLON, EOF, RBRACE, RPAREN, RBRACK, COMMA, COLON, ASSIGN:
		return ILLEGAL
	}
	p.error(p.pos, diag.NoSuchOperator, "there's no "+p.lit+" operator: write "+op.String())
	p.tok = op
	p.toks[p.i].tok = op
	return op
}

// strictEqual reports JavaScript's === and !==, at the == or the != just
// read, and takes the = after it.
func (p *parser) strictEqual(op Token, opPos Pos) {
	if (op == EQL || op == NEQ) && p.tok == ASSIGN && p.pos == opPos+2 {
		p.error(opPos, diag.NoSuchOperator, "there's no "+op.String()+"= operator: write "+op.String()+", which compares values of one type")
		p.next()
	}
}

// markup reports a view written as JSX, at its <, and gives up on the
// rest of the file: its text and its tags aren't Asuka's to read.
func (p *parser) markup() bool {
	next := p.peek(1)
	if p.tok != LSS || next != IDENT && next != GTR || p.toks[p.i+1].pos != p.pos+1 {
		return false
	}
	p.error(p.pos, diag.SyntaxError, "there's no JSX: a view is a call, with its props and children in a block, Column { gap: 8; Text(\"Hi\") { font: .title } }")
	line := p.line(p.pos)
	kept := p.errors[:0]
	for _, e := range p.errors {
		if e.Pos.Line <= line { // the scanner's, of what follows
			kept = append(kept, e)
		}
	}
	p.errors = kept
	p.bail = true
	p.i = len(p.toks) - 1
	t := p.toks[p.i]
	p.tok, p.pos, p.lit = t.tok, t.pos, t.lit
	return true
}
