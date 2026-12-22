package check

import (
	"sort"
	"strings"

	"github.com/egoist/asuka/lang/diag"
	"github.com/egoist/asuka/lang/prelude"
	"github.com/egoist/asuka/lang/syntax"
)

// A Checker checks a program's packages, one at a time, in dependency
// order: the prelude when it's made, then each package with the
// packages it imports already checked.
type Checker struct {
	// measure is the bench's measure block being checked, the one place
	// a measure statement may be (testing.go).
	measure []*syntax.MeasureStmt
	// accVars: the vars the lowering reads as accessors (SetAccessorVar).
	accVars map[*Var]bool
	// shaderDecls are the shader declarations by their components'
	// program calls (shaderlang.go).
	shaderDecls map[*syntax.CallExpr]*syntax.ShaderDecl
	fset        *syntax.FileSet
	info        *Info
	diags       []Diagnostic
	errLines    map[string]bool

	universe *Scope
	catalog  *Catalog // the app's catalogs (tr), or nil
	trScope  *Scope   // per-checker child of prelude.Scope holding tr when catalog != nil
	prelude  *Package
	pkgs     []*Package
	std      map[string]*Package

	// defines are the build's constants, by key (@define; SetDefines).
	defines map[string]Define

	// While checking a package.
	pkg        *Package
	fileScopes map[syntax.Node]*Scope // a declaration's file's scope
	styles     map[string]*StyleDef

	// While checking a body.
	ctx     *FuncCtx
	scope   *Scope
	inTry   int              // inside try's operand
	inAwait int              // inside await's operand
	negLit  *syntax.BasicLit // an int literal - negates: its range is the negation's, checked there
	handled int              // inside a do block with a catch-all
	partial *partialCatch    // inside a do or a catch that doesn't take every error
	// pendingThrows: what a partial catch may leave, decided once the
	// error sets are known (errsets.go); erroring is the function whose
	// tried call callEffects is checking, for its errors.
	pendingThrows []pendingThrow
	// What catch clauses that take everything bind, their region by
	// clause (errsets.go), and the matches of them left to decide.
	caught         map[*Var]caughtVar
	clauseRegion   map[*syntax.CatchClause]*errRegion
	pendingMatches []pendingMatch
	// loadCalls are the calls loads make: tasks', not bindings'.
	loadCalls map[*syntax.CallExpr]bool
	erroring  *Function
	warns     []Diagnostic
	// The local fns' groups, and where their fns are used (by name),
	// for finishLocalFns.
	localGroups []*LocalGroup
	localUses   []localUse
	loops       int
	// The pattern being checked at the top of a match's arm, an if let's
	// or a let … else's, and the value it's matched with: a type test's
	// error names it (s is always a Circle).
	patTop     syntax.Pattern
	patSubject syntax.Expr
	curGlobal  *Global
	resolving  map[any]bool
	styleValue int       // checking a style: value, where the parser lets an if go without an else
	defaultOf  *TypeName // checking a default of this type's field (or its case's payload)

	chained map[syntax.Expr]bool // the members and calls of a ?. chain
	// The Routes around the views checked: the Router, the path the
	// Routes' paths make (routeKnown: they're constants); and the hrefs
	// made of routed screens' calls, resolved once every Router is.
	router     *ElementCall
	routePath  string
	routeKnown bool
	hrefs      []*Href
	nextTP     int
	loadOK     bool
	loaded     map[*Function]bool  // what loads call (reload's key)
	reloads    []*syntax.UnaryExpr // the reloads, checked against loaded once the program's whole
	inDefer    int
	free       map[*TypeParam]bool
	spawns     []*FuncCtx
	loopCalls  []*loopCall           // http.serve with workers: their closures, checked in finalize (threads.go)
	localInits map[*Var]syntax.Expr // locals' initializers, as threads.go finds them
	effects    []effectCheck     // whose writes finalize checks
	viewFors   []*syntax.ForStmt // in views, without a key: finalize checks their items are constant
	errT       *TypeName         // Error
	// Generic calls, for the type parameters read or written as JSON
	// (checked once every body has said which: jsonGenerics).
	genericCalls []genericCall
	// typeApps are the generic types written with their arguments before
	// a static member (Box<int> of Box<int>.empty()): the type they make.
	typeApps    map[*syntax.TypeApp]*Named
	instances   []instance   // where generics get their type arguments (instances.go)
	laterChecks []func()     // checks for when the package's declarations are whole
	lvalueWhole syntax.Expr  // the target of the = (or bind) lvalue checks: a prop assigned whole
	mutName     string       // the mut fn whose receiver lvalue checks, for its errors
	labels      []*loopLabel // the named loops around, innermost last
	// The built-in methods' and functions' signatures that name the
	// prelude's types, read with this checker's prelude.
	sigs        map[*Method]parsedSig
	fsigs       map[*RuntimeFunc]parsedSig
	jsonTP      map[*TypeParam]bool // type parameters read or written as JSON: each call's argument must be JSON
	bindingArgs bool                // inferArgs checks each argument as a binding (a store's)
	loose       *looseLambda        // the closure inferArgs checks next gives the call's result, maybe an optional
	tried       *syntax.CallExpr    // the call a try is of, where an optional (triedOpt) is expected of the try
	triedOpt    Type
	// The closures whose async-ness or throws came from their bodies, by
	// their types: their calls' errors say what made them so.
	inferredFx map[Type]*inferredFx
	// lambdaThrew: whether each closure's body throws, for the built-in
	// methods that throw when their closure does (Method.Rethrows).
	lambdaThrew map[*syntax.LambdaExpr]bool
	// jsonPkg is std/json, checked with the prelude (stdJSON).
	jsonPkg *Package
}

// NewChecker makes a checker and checks the prelude with it.
// When fset is empty or was seeded with SeedFileSet, it reuses the
// cached immutable prelude instead of re-parsing and re-checking it.
func NewChecker(fset *syntax.FileSet) *Checker {
	return newChecker(fset, false)
}

// NewCheckerMutablePrelude makes a checker with a fresh prelude package
// (used when a package extends a prelude enum with an interface conformance).
func NewCheckerMutablePrelude(fset *syntax.FileSet) *Checker {
	return newChecker(fset, true)
}

func newChecker(fset *syntax.FileSet, mutablePrelude bool) *Checker {
	snap := getPrelude()
	if !mutablePrelude && fset != nil && (fset.HasBase(snap.fset) || fset.IncludeBase(snap.fset)) {
		return &Checker{
			fset:      fset,
			info:      cloneInfoFrom(snap.info),
			errLines:  map[string]bool{},
			std:       map[string]*Package{},
			resolving: map[any]bool{},
			chained:   map[syntax.Expr]bool{},
			sigs:      map[*Method]parsedSig{},
			fsigs:     map[*RuntimeFunc]parsedSig{},
			universe:  snap.universe,
			prelude:   snap.prelude,
			errT:      errorT,
		}
	}
	c := &Checker{
		fset:      fset,
		info:      newInfo(),
		errLines:  map[string]bool{},
		std:       map[string]*Package{},
		resolving: map[any]bool{},
		chained:   map[syntax.Expr]bool{},
		sigs:      map[*Method]parsedSig{},
		fsigs:     map[*RuntimeFunc]parsedSig{},
		universe:  snap.universe,
		errT:      errorT,
	}
	var files []*syntax.SourceFile
	for _, src := range prelude.Sources() {
		f, errs := syntax.ParseFile(fset, src.Name, src.Text)
		for _, e := range errs {
			c.diags = append(c.diags, FromSyntax(e))
		}
		files = append(files, f)
	}
	c.prelude = &Package{Path: "prelude", Name: "prelude", Prelude: true}
	c.prelude.Scope = NewScope(c.universe)
	c.checkFiles(c.prelude, files, nil)
	// What a shader's component is made of, under names no app writes
	// (shaderlang.go).
	for alias, name := range map[string]string{shaderElement: "Shader", shaderUniform: "Uniform", shaderColor: "colorUniform", shaderEffect: "ShaderEffect"} {
		if o := c.prelude.Scope.Lookup(name); o != nil {
			c.prelude.Scope.InsertAs(alias, o)
		}
	}
	return c
}

// Fset is the file set positions are in.
func (c *Checker) Fset() *syntax.FileSet { return c.fset }

// Std returns the standard library's package at path (std/json), one
// the compiler provides, or nil.
func (c *Checker) Std(path string) *Package {
	if p, ok := c.std[path]; ok {
		return p
	}
	p := c.makeStd(path)
	if p != nil {
		c.std[path] = p
	}
	return p
}

// CheckPackage checks a package's files. imports maps each import path
// its files use to the package (checked already).
func (c *Checker) CheckPackage(path, name string, files []*syntax.SourceFile, imports map[string]*Package) *Package {
	return c.CheckPackageIn(path, name, "", files, imports)
}

// CheckPackageIn is CheckPackage of the package in dir, where its
// assets/ are (assets.text).
func (c *Checker) CheckPackageIn(path, name, dir string, files []*syntax.SourceFile, imports map[string]*Package) *Package {
	p := &Package{Path: path, Name: name, Dir: dir, qualify: path != ""}
	parent := c.prelude.Scope
	if c.trScope != nil {
		parent = c.trScope
	}
	p.Scope = NewScope(parent)
	c.checkFiles(p, files, imports)
	return p
}

// Program is what the checker made of the packages so far.
func (c *Checker) Program(root *Package) *Program {
	c.finishLocalFns()
	c.finalize()
	c.jsonGenerics()
	c.instanceCycles()
	c.routeHrefs()
	c.reloadsLoaded()
	main := c.entry(root)
	pkgs := append([]*Package{c.prelude}, c.pkgs...)
	diags := append([]Diagnostic{}, c.diags...)
	sort.SliceStable(diags, func(i, j int) bool {
		a, b := diags[i].Pos, diags[j].Pos
		if a.Filename != b.Filename {
			return a.Filename < b.Filename
		}
		return a.Offset < b.Offset
	})
	return &Program{Fset: c.fset, Packages: pkgs, Prelude: c.prelude, Root: root, Main: main, Info: c.info, Diags: diags, Warnings: append([]Diagnostic{}, c.warns...), Catalog: c.catalog, checker: c}
}

// entry finds the root package's fn main, which makes it a program (a
// command-line tool, docs/programs.md): main takes no parameters (the
// arguments are platform/os's), returns nothing (os.exit sets the exit
// code), and may be async and throw. A program has no app block and
// shows no views. Only the root package's main is an entry: an imported
// package's is a function as any other.
func (c *Checker) entry(root *Package) *Function {
	if root == nil {
		return nil
	}
	var main *Function
	for _, f := range root.Funcs {
		if f.Name() == "main" && f.Recv == nil && f.Static == nil {
			main = f
		}
	}
	if main == nil {
		return nil
	}
	d := main.Decl
	if root.App != nil {
		c.errorf(d.Name, diag.InvalidEntry, "a package is an app or a program, not both: it has an app block and fn main (rename main to call it from the app)")
	}
	if d.Native.IsValid() || d.Extern.IsValid() {
		c.errorf(d.Name, diag.FnBody, "fn main is the program's entry: it has a body")
	}
	if len(main.TypeParams) > 0 {
		c.errorf(d.Name, diag.InvalidEntry, "fn main is the program's entry: it has no type parameters")
	}
	if len(main.Sig.Params) > 0 {
		c.errorf(d.Params, diag.InvalidEntry, "fn main takes no parameters: the program's arguments are os.args() (import platform/os)")
	}
	if r := main.Sig.Result; r != Void && r != Never {
		c.errorf(d.Result, diag.InvalidEntry, "fn main returns nothing: os.exit(code) ends the program with a code")
	}
	for _, t := range root.Types {
		if root.App == nil && t.Kind == ComponentType && t.Comp != nil && !t.Comp.Store {
			c.errorPos(t.Pos(), diag.InvalidEntry, "a program shows no views: %s needs an app (an app block, without fn main)", t.Name())
		}
	}
	return main
}

// ---------------------------------------------------------------------
// Diagnostics

func (c *Checker) errorf(n syntax.Node, code *diag.Code, format string, args ...any) {
	var pos, end syntax.Position
	if n != nil {
		r := n.Range()
		pos = c.fset.Position(r.Start)
		end = c.fset.Position(r.End)
	}
	c.errorAt(pos, end, code, format, args...)
}

// warnf reports what's worth saying that doesn't stop the build.
func (c *Checker) warnf(n syntax.Node, code *diag.Code, format string, args ...any) {
	r := n.Range()
	pos, end := c.fset.Position(r.Start), c.fset.Position(r.End)
	d := newDiagnostic(pos, end, code, format, args...)
	key := "warning " + pos.String() + d.Msg
	if c.errLines[key] {
		return
	}
	c.errLines[key] = true
	c.warns = append(c.warns, d)
}

func (c *Checker) errorPos(p syntax.Pos, code *diag.Code, format string, args ...any) {
	pos := c.fset.Position(p)
	c.errorAt(pos, pos, code, format, args...)
}

func (c *Checker) errorAt(pos, end syntax.Position, code *diag.Code, format string, args ...any) {
	d := newDiagnostic(pos, end, code, format, args...)
	// One error per position: a mistake reported once.
	key := pos.String() + d.Msg
	if c.errLines[key] {
		return
	}
	c.errLines[key] = true
	c.diags = append(c.diags, d)
}

// ---------------------------------------------------------------------
// The universe: the types and functions built into the compiler

func buildUniverse() *Scope {
	u := NewScope(nil)
	for _, t := range []*Basic{Int, Float, Bool, String, Bytes, Void, Duration, Color, Length, View, Graphics, Path, Ref, Pointer, TestApp, I8, I16, I32, U8, U16, U32, U64, Char} {
		u.Insert(&TypeName{object: object{name: t.name}, Kind: BasicType, Type: t, resolved: true})
	}
	// Error: the interface every error has, one for every checker, as
	// the basic types are (what Loading<T>'s failed case holds).
	u.Insert(errorT)
	u.Insert(loadingT)
	for _, b := range []struct {
		name string
		id   BuiltinID
	}{
		{"print", BPrint}, {"eprint", BEprint}, {"hashOf", BHashOf}, {"expect", BExpect}, {"sleep", BSleep}, {"all", BAll}, {"race", BRace},
		{"mount", BMount}, {"idle", BIdle}, {"push", BPush}, {"pop", BPop}, {"present", BPresent},
		{"dismiss", BDismiss}, {"min", BMin}, {"max", BMax}, {"abs", BAbs}, {"float", BFloat},
		{"int", BInt}, {"panic", BPanic}, {"withTimeout", BWithTimeout}, {"Stream", BStream}, {"Set", BSet}, {"Seq", BSeq},
		{"environment", BEnvironment}, {"live", BLive}, {"animate", BAnimate}, {shaderProgram, BShader},
		{"never", BNever}, {"navigate", BNavigate}, {"replace", BReplace}, {"peek", BPeek},
		{"keep", BKeep}, {"expectSnapshot", BSnapshot}, {"expectInlineSnapshot", BInline},
	} {
		u.Insert(&Builtin{object: object{name: b.name}, ID: b.id})
	}
	for _, f := range RuntimeFuncs {
		u.Insert(&Builtin{object: object{name: f.Name}, ID: BRuntime, Fn: f})
	}
	// router: the router's builtins, a package of the universe.
	rp := &Package{Path: "router", Name: "router"}
	rp.Scope = NewScope(nil)
	for _, f := range RouterFuncs {
		rp.Scope.Insert(&Builtin{object: object{name: f.Name}, ID: BRuntime, Fn: f})
	}
	u.Insert(&PkgName{object: object{name: "router"}, Pkg: rp})
	// window: the app's windows, a package of the universe as router is.
	wp := &Package{Path: "window", Name: "window"}
	wp.Scope = NewScope(nil)
	for _, f := range WindowFuncs {
		wp.Scope.Insert(&Builtin{object: object{name: f.Name}, ID: BRuntime, Fn: f})
	}
	u.Insert(&PkgName{object: object{name: "window"}, Pkg: wp})
	// undo: the app's undo stack, a package of the universe as window is.
	up := &Package{Path: "undo", Name: "undo"}
	up.Scope = NewScope(nil)
	for _, f := range UndoFuncs {
		up.Scope.Insert(&Builtin{object: object{name: f.Name}, ID: BRuntime, Fn: f})
	}
	u.Insert(&PkgName{object: object{name: "undo"}, Pkg: up})
	return u
}

// otherIntNames are other languages' names of the integer types, and
// what they are here.
var otherIntNames = map[string]string{
	"i64": "an int is 64 bits, signed: write int", "int64": "an int is 64 bits, signed: write int",
	"isize": "write int (64 bits)", "usize": "write int (64 bits; indexes and counts are ints)", "uint": "write u64, or int",
	"byte": "a byte is a u8", "int8": "write i8", "int16": "write i16", "int32": "write i32",
	"uint8": "write u8", "uint16": "write u16", "uint32": "write u32", "uint64": "write u64",
	"f64": "write float (64 bits)", "double": "write float (64 bits)", "f32": "write float (a float is 64 bits)",
}

// ErrorType is the Error interface.
func (c *Checker) ErrorType() Type { return c.errT.Type }

// ---------------------------------------------------------------------
// Packages

func (c *Checker) checkFiles(p *Package, files []*syntax.SourceFile, imports map[string]*Package) {
	saved := c.pkg
	savedFS := c.fileScopes
	savedStyles := c.styles
	savedLater := c.laterChecks
	c.pkg = p
	c.fileScopes = map[syntax.Node]*Scope{}
	c.styles = map[string]*StyleDef{}
	c.laterChecks = nil
	p.Files = files
	if !p.Prelude {
		c.pkgs = append(c.pkgs, p)
	}

	// Collect every declaration's name first: a package's files see
	// each other's declarations, in any order.
	for _, f := range files {
		fs := NewScope(p.Scope)
		if p.fileScopes == nil {
			p.fileScopes = map[*syntax.SourceFile]*Scope{}
		}
		p.fileScopes[f] = fs
		for _, imp := range f.Imports {
			c.importDecl(fs, imp, imports)
		}
		for _, d := range f.Decls {
			if pd, ok := d.(*syntax.PreviewDecl); ok {
				// A preview is a component no name declares (preview.go).
				c.collectPreview(p, pd, fs)
				continue
			}
			if sd, ok := d.(*syntax.ShaderDecl); ok {
				// A shader is a component, or an effect's function (shaderlang.go).
				d = c.shaderDecl(sd)
				c.fileScopes[sd] = fs
			}
			c.fileScopes[d] = fs
			c.collect(p, d)
		}
	}
	// Then the types' insides, the functions' signatures, and the bodies.
	for _, t := range p.Types {
		c.resolveType(t)
	}
	for _, t := range p.Types {
		c.typeMembers(t)
	}
	for _, e := range p.Exts {
		c.extMembers(e)
	}
	c.structCycles(p)
	for _, f := range p.Funcs {
		c.funcSig(f)
	}
	for _, t := range p.Types {
		c.resolveOwn(t)
	}
	for _, e := range p.Exts {
		c.resolveOwnExt(e)
	}
	for _, g := range p.Globals {
		c.globalType(g)
	}
	c.checkStyles(p)
	for _, t := range p.Types {
		c.typeBodies(t)
	}
	for _, e := range p.Exts {
		c.extBodies(e)
	}
	for _, f := range p.Funcs {
		c.funcBody(f)
	}
	for _, t := range p.Tests {
		c.testBody(t)
	}
	c.previewChecks(p)
	if p.App != nil {
		c.appBody(p)
	}
	for len(c.laterChecks) > 0 {
		f := c.laterChecks[0]
		c.laterChecks = c.laterChecks[1:]
		f()
	}
	c.pkg = saved
	c.fileScopes = savedFS
	c.styles = savedStyles
	c.laterChecks = savedLater
}

func (c *Checker) importDecl(fs *Scope, imp *syntax.ImportDecl, imports map[string]*Package) {
	path := imp.PathString()
	ip, found := imports[path]
	if found && ip == nil {
		// The compiler couldn't load it, and said so.
		c.brokenImport(fs, imp)
		return
	}
	if ip == nil {
		ip = c.Std(path)
	}
	if ip == nil && path == "std/assets" {
		c.errorf(imp, diag.UnknownPackage, "std/assets is std/embed now: embed.text(\"assets/reply.md\"), its paths relative to the package's directory")
		c.brokenImport(fs, imp)
		return
	}
	if ip == nil {
		c.errorf(imp, diag.UnknownPackage, "no package %s: %s", path, importHint(imp))
		c.brokenImport(fs, imp)
		return
	}
	c.info.Imports[imp] = ip
	if !contains(c.pkg.Imports, ip) {
		c.pkg.Imports = append(c.pkg.Imports, ip)
	}
	if imp.Names != nil {
		for _, n := range imp.Names {
			o := ip.Scope.LookupLocal(n.Name)
			if o == nil {
				c.errorf(n, diag.UnknownMember, "package %s has no %s", path, n.Name)
				continue
			}
			if !c.exported(ip, o) {
				c.errorf(n, diag.NotPub, "%s isn't pub in package %s: it's private to it", n.Name, path)
			}
			c.info.Defs[n] = o
			if old := fs.Insert(o); old != nil && old != o {
				c.errorf(n, diag.DuplicateDeclaration, "%s is imported twice", n.Name)
			}
		}
		if imp.Alias == nil {
			return
		}
	}
	name := ip.Name
	if imp.Alias != nil {
		name = imp.Alias.Name
	} else if !syntax.IsIdentifier(name) {
		c.errorf(imp, diag.SyntaxError, "import %s as a name: %s isn't one", path, name)
		return
	}
	pn := &PkgName{object: object{name, imp.Start}, Pkg: ip}
	if old := fs.Insert(pn); old != nil {
		c.errorf(imp, diag.DuplicateDeclaration, "%s is imported twice (import it as another name: import %s as other)", name, path)
	}
}

// brokenImport declares the name of an import that failed (reported) as
// a package without members, so that what the file uses of it isn't
// reported again, once per use.
func (c *Checker) brokenImport(fs *Scope, imp *syntax.ImportDecl) {
	path := imp.PathString()
	name := path[strings.LastIndexByte(path, '/')+1:]
	if imp.Alias != nil {
		name = imp.Alias.Name
	}
	if imp.Names != nil && imp.Alias == nil || !syntax.IsIdentifier(name) {
		return
	}
	broken := &Package{Path: path, Name: name, Scope: NewScope(nil), Broken: true}
	fs.Insert(&PkgName{object: object{name, imp.Start}, Pkg: broken})
}

func importHint(imp *syntax.ImportDecl) string {
	if imp.Relative {
		return "a package beside this one is a directory of .asuka files"
	}
	return "the standard library is std/<name> and the platform SDK platform/<name> (https://asuka.egoist.dev/docs/stdlib); a dependency is added with asuka add"
}

func contains[T comparable](s []T, x T) bool {
	for _, y := range s {
		if y == x {
			return true
		}
	}
	return false
}

// exported reports whether o, declared in p, may be used from another
// package.
func (c *Checker) exported(p *Package, o Object) bool {
	if p.Prelude || p.Path == "" || StdPath(p.Path) && p.Dir == "" {
		return true
	}
	switch x := o.(type) {
	case *TypeName:
		return pubOf(x.Decl)
	case *Function:
		return x.Decl != nil && x.Decl.Pub.IsValid()
	case *Global:
		return x.Pub
	case *Builtin:
		return true
	}
	return true
}

func pubOf(n syntax.Node) bool {
	switch d := n.(type) {
	case *syntax.StructDecl:
		return d.Pub.IsValid()
	case *syntax.EnumDecl:
		return d.Pub.IsValid()
	case *syntax.InterfaceDecl:
		return d.Pub.IsValid()
	case *syntax.ComponentDecl:
		return d.Pub.IsValid()
	case *syntax.ScreenDecl:
		return d.Pub.IsValid()
	case *syntax.StoreDecl:
		return d.Pub.IsValid()
	case *syntax.WorkerDecl:
		return d.Pub.IsValid()
	case *syntax.TypeAliasDecl:
		return d.Pub.IsValid()
	case *syntax.ExternTypeDecl:
		return d.Pub.IsValid()
	}
	return true
}

// collect declares d's name in the package.
func (c *Checker) collect(p *Package, d syntax.Decl) {
	declare := func(id *syntax.Ident, o Object) {
		c.info.Defs[id] = o
		if c.builtinForm(id) {
			return
		}
		if old := p.Scope.Insert(o); old != nil {
			c.errorf(id, diag.DuplicateDeclaration, "%s is declared twice in package %s (the other is at %s)", id.Name, pkgLabel(p), c.fset.Position(old.Pos()))
		}
	}
	switch d := d.(type) {
	case *syntax.StructDecl:
		t := &TypeName{object: object{d.Name.Name, d.Name.Start}, Pkg: p, Kind: StructType, Decl: d, Extern: d.Extern.IsValid()}
		p.Types = append(p.Types, t)
		declare(d.Name, t)
	case *syntax.ExternTypeDecl:
		t := &TypeName{object: object{d.Name.Name, d.Name.Start}, Pkg: p, Kind: ExternType, Decl: d}
		p.Types = append(p.Types, t)
		declare(d.Name, t)
	case *syntax.EnumDecl:
		t := &TypeName{object: object{d.Name.Name, d.Name.Start}, Pkg: p, Kind: EnumType, Decl: d}
		p.Types = append(p.Types, t)
		declare(d.Name, t)
	case *syntax.InterfaceDecl:
		t := &TypeName{object: object{d.Name.Name, d.Name.Start}, Pkg: p, Kind: InterfaceType, Decl: d, Native: d.Native.IsValid()}
		if t.Native {
			for _, o := range p.Types {
				if o.Native {
					t.NativeIndex++
				}
			}
		}
		p.Types = append(p.Types, t)
		declare(d.Name, t)
	case *syntax.TypeAliasDecl:
		t := &TypeName{object: object{d.Name.Name, d.Name.Start}, Pkg: p, Kind: AliasType, Decl: d}
		p.Types = append(p.Types, t)
		declare(d.Name, t)
	case *syntax.ComponentDecl:
		t := &TypeName{object: object{d.Name.Name, d.Name.Start}, Pkg: p, Kind: ComponentType, Decl: d}
		t.Comp = &Component{Native: d.Native.IsValid(), Body: d.Body}
		if p.Prelude {
			t.Comp.Element = prelude.FindElement(d.Name.Name)
			t.Comp.Style = d.Name.Name == "Style"
		}
		p.Types = append(p.Types, t)
		declare(d.Name, t)
	case *syntax.ScreenDecl:
		t := &TypeName{object: object{d.Name.Name, d.Name.Start}, Pkg: p, Kind: ComponentType, Decl: d}
		t.Comp = &Component{Screen: true, Body: d.Body}
		p.Types = append(p.Types, t)
		declare(d.Name, t)
	case *syntax.StoreDecl:
		t := &TypeName{object: object{d.Name.Name, d.Name.Start}, Pkg: p, Kind: StoreType, Decl: d}
		t.Comp = &Component{Store: true, Body: d.Body}
		p.Types = append(p.Types, t)
		declare(d.Name, t)
	case *syntax.WorkerDecl:
		t := &TypeName{object: object{d.Name.Name, d.Name.Start}, Pkg: p, Kind: WorkerType, Decl: d}
		t.Comp = &Component{Worker: true, Body: d.Body}
		p.Types = append(p.Types, t)
		declare(d.Name, t)
	case *syntax.FuncDecl:
		f := &Function{object: object{d.Name.Name, d.Name.Start}, Pkg: p, Decl: d}
		p.Funcs = append(p.Funcs, f)
		declare(d.Name, f)
	case *syntax.StateDecl:
		g := &Global{object: object{d.Name.Name, d.Name.Start}, Pkg: p, Kind: StateGlobal, Decl: d, Value: d.Value, Pub: d.Pub.IsValid()}
		p.Globals = append(p.Globals, g)
		declare(d.Name, g)
	case *syntax.LetDecl:
		c.noLetElse(d)
		bp, ok := d.Pattern.(*syntax.BindPat)
		if !ok {
			c.errorf(d.Pattern, diag.InvalidDeclaration, "a let at the top of a file names one value: let name = …")
			return
		}
		kind := ConstGlobal
		if d.Keyword == syntax.VAR {
			kind = VarGlobal
		}
		g := &Global{object: object{bp.Name.Name, bp.Name.Start}, Pkg: p, Kind: kind, Decl: d, Value: d.Value, Pub: d.Pub.IsValid()}
		p.Globals = append(p.Globals, g)
		declare(bp.Name, g)
	case *syntax.StyleDecl:
		c.collectStyle(p, d)
	case *syntax.AppDecl:
		if p.App != nil {
			c.errorf(d, diag.DuplicateDeclaration, "a package has one app")
		}
		p.App = d
	case *syntax.TestDecl:
		p.Tests = append(p.Tests, &Test{Name: unquoteSimple(d.Name), Decl: d, Pkg: p})
	case *syntax.BenchDecl:
		p.Tests = append(p.Tests, &Test{Name: unquoteSimple(d.Name), Bench: d, Pkg: p})
	case *syntax.ExtendDecl:
		c.collectExtend(p, d)
	}
}

func pkgLabel(p *Package) string {
	if p.Path == "" {
		return "main"
	}
	return p.Path
}

// unquoteSimple is a string literal's text, without interpolations.
func unquoteSimple(s *syntax.StringLit) string {
	if s == nil {
		return ""
	}
	t, _ := Unescape(strings.Join(s.Segments, ""), s.Raw)
	return t
}

// ---------------------------------------------------------------------
// Scopes

func (c *Checker) declScope(d syntax.Node) *Scope {
	if s := c.fileScopes[d]; s != nil {
		return s
	}
	return c.pkg.Scope
}

func (c *Checker) openScope() { c.scope = NewScope(c.scope) }
func (c *Checker) closeScope() {
	if c.scope != nil {
		c.scope = c.scope.parent
	}
}

func (c *Checker) declareVar(id *syntax.Ident, t Type, mutable bool) *Var {
	v := &Var{object: object{id.Name, id.Start}, Type: t, Mutable: mutable, Ctx: c.ctx}
	c.info.Defs[id] = v
	if id.Name == "_" {
		return v
	}
	if c.builtinForm(id) {
		return v
	}
	if old := c.scope.LookupLocal(id.Name); old != nil {
		c.errorf(id, diag.DuplicateDeclaration, "%s is declared twice here: give one another name", id.Name)
	}
	c.scope.Insert(v)
	return v
}

// builtinForm reports a declaration of a name the language's own forms
// take, which isn't declared: peek, which reads without following, as
// load is a form.
func (c *Checker) builtinForm(id *syntax.Ident) bool {
	if id.Name == "peek" {
		c.errorf(id, diag.ReservedName, "peek is built in (it reads a value without following it): name this otherwise")
		return true
	}
	return false
}

// lookup finds a name from the current scope out.
func (c *Checker) lookup(name string) Object {
	if c.scope != nil {
		return c.scope.Lookup(name)
	}
	return c.pkg.Scope.Lookup(name)
}

// lookupType finds the type named name in scope (a value of the name
// doesn't hide it).
func (c *Checker) lookupType(name string) *TypeName {
	if c.scope != nil {
		return c.scope.LookupType(name)
	}
	return c.pkg.Scope.LookupType(name)
}

// enter starts checking a function body.
func (c *Checker) enter(kind CtxKind, node syntax.Node, name string) *FuncCtx {
	ctx := &FuncCtx{Kind: kind, Parent: c.ctx, Node: node, Name: name}
	if c.ctx != nil {
		ctx.Comp = c.ctx.Comp
		ctx.Self = c.ctx.Self
	}
	if node != nil {
		c.info.Ctxs[node] = ctx
	}
	c.ctx = ctx
	c.openScope()
	ctx.scope = c.scope
	return ctx
}

func (c *Checker) leave(saved *FuncCtx) {
	c.closeScope()
	if c.ctx != nil && c.ctx.Parent != nil && c.ctx.readsState {
		// A closure's reads are its maker's when it runs (bindings,
		// handlers): conservatively, the maker reads state too.
		c.ctx.Parent.readsState = true
	}
	if c.ctx != nil && c.ctx.Parent != nil && c.ctx.peeksState {
		c.ctx.Parent.peeksState = true
	}
	if c.ctx != nil && c.ctx.Parent != nil {
		c.ctx.Parent.closureUses(c.ctx)
	}
	c.ctx = saved
}

// ---------------------------------------------------------------------
// Type expressions

func (c *Checker) typeExpr(t syntax.Type) Type {
	switch t := t.(type) {
	case nil:
		return Invalid
	case *syntax.BadType:
		return Invalid
	case *syntax.ArrayType:
		return &Array{c.typeExpr(t.Elem)}
	case *syntax.MapType:
		k := c.typeExpr(t.Key)
		c.checkHashable(k, t.Key, "a map's key", true)
		return &Map{k, c.typeExpr(t.Value)}
	case *syntax.OptionalType:
		e := c.typeExpr(t.Elem)
		if e == Void {
			c.errorf(t, diag.NotAType, "void? isn't a type: use bool")
			return Invalid
		}
		if _, ok := unparenType(t.Elem).(*syntax.OptionalType); ok && IsOptional(e) {
			// Optionals don't nest (a generic T? of an optional T is that
			// T); written twice, it says what it isn't.
			c.errorf(t, diag.NotAType, "%s? is the same as %s: one ? is enough", typeString(e), typeString(e))
		}
		return MakeOptional(e)
	case *syntax.TupleType:
		if len(t.Elems) == 0 {
			return Void
		}
		if len(t.Elems) == 1 {
			return c.typeExpr(t.Elems[0])
		}
		var es []Type
		for _, e := range t.Elems {
			es = append(es, c.typeExpr(e))
		}
		return &Tuple{es}
	case *syntax.FuncType:
		ft := &FuncType{Async: t.Async.IsValid(), Throws: t.Throws.IsValid(), Result: Void}
		for _, p := range t.Params {
			ft.Params = append(ft.Params, c.typeExpr(p))
		}
		if t.Result != nil {
			ft.Result = c.typeExpr(t.Result)
		}
		return ft
	case *syntax.NamedType:
		return c.namedType(t)
	}
	return Invalid
}

func (c *Checker) namedType(t *syntax.NamedType) Type {
	var o Object
	name := t.Path[len(t.Path)-1].Name
	if len(t.Path) == 1 {
		switch name {
		case "Stream":
			if o, _ := c.lookup(name).(*Builtin); o != nil && o.ID == BStream {
				if len(t.Args) != 1 {
					c.errorf(t, diag.TypeArguments, "Stream takes one type: Stream<T>")
					return Invalid
				}
				return &Stream{c.typeExpr(t.Args[0])}
			}
		case "Set":
			if o, _ := c.lookup(name).(*Builtin); o != nil && o.ID == BSet {
				if len(t.Args) != 1 {
					c.errorf(t, diag.TypeArguments, "Set takes one type: Set<T>")
					return Invalid
				}
				return c.setOf(c.typeExpr(t.Args[0]), t.Args[0], true)
			}
		case "Seq":
			if o, _ := c.lookup(name).(*Builtin); o != nil && o.ID == BSeq {
				if len(t.Args) != 1 {
					c.errorf(t, diag.TypeArguments, "Seq takes one type: Seq<T>")
					return Invalid
				}
				return &Seq{c.typeExpr(t.Args[0])}
			}
		case "BTree":
			// The runtime's B-tree (Tree): the standard library's own
			// (std/collections'), unless a package declares a type of the
			// name.
			if c.pkg != nil && StdPath(c.pkg.Path) && c.lookupType(name) == nil {
				if len(t.Args) != 2 {
					c.errorf(t, diag.TypeArguments, "BTree takes two types: BTree<K, V>")
					return Invalid
				}
				return &Tree{c.typeExpr(t.Args[0]), c.typeExpr(t.Args[1])}
			}
		case "never":
			// What a function that never returns gives (os.exit): the
			// builtin never()'s name, as a type.
			if o, _ := c.lookup(name).(*Builtin); o != nil && o.ID == BNever && len(t.Args) == 0 {
				return Never
			}
		case "Task":
			if c.lookup(name) == nil {
				if len(t.Args) != 1 {
					c.errorf(t, diag.TypeArguments, "Task takes one type: Task<T>")
					return Invalid
				}
				return &Task{c.typeExpr(t.Args[0])}
			}
		}
		if tn := c.lookupType(name); tn != nil {
			o = tn
		} else {
			o = c.lookup(name)
		}
		if o == nil {
			if IsCTypeName(name) {
				c.errorf(t, diag.NotCType, "%s is a C type: it's written in extern declarations, and Asuka sees it as %s", name, aType(CTypeAsuka(name)))
				return Invalid
			}
			alt, ok := otherIntNames[name]
			if !ok {
				alt, ok = typeHabits[name]
			}
			if ok {
				c.errorf(t, diag.UndefinedName, "unknown type %s: %s", name, alt)
				return Invalid
			}
			c.errorHint(t, diag.UndefinedName, c.suggest(name), "unknown type %s", name)
			return Invalid
		}
		c.info.Uses[t.Path[0]] = o
		c.hiddenObj(t, name, o)
	} else {
		pn, ok := c.lookup(t.Path[0].Name).(*PkgName)
		if !ok {
			// A type's nested name isn't a thing: Foo.Bar.
			c.errorf(t, diag.UndefinedName, "unknown type %s (%s isn't an imported package)", joinPath(t.Path), t.Path[0].Name)
			return Invalid
		}
		c.info.Uses[t.Path[0]] = pn
		o = pn.Pkg.Scope.LookupLocal(name)
		if o == nil && pn.Pkg.Broken {
			return Invalid
		}
		if o == nil {
			c.errorf(t, diag.UnknownMember, "package %s has no type %s", pn.Pkg.Path, name)
			return Invalid
		}
		if len(t.Path) == 2 {
			c.info.Uses[t.Path[1]] = o
		}
		if !c.exported(pn.Pkg, o) {
			c.errorf(t, diag.NotPub, "%s isn't pub in package %s", name, pn.Pkg.Path)
		}
	}
	tn, ok := o.(*TypeName)
	if !ok {
		c.errorf(t, diag.NotAType, "%s isn't a type", name)
		return Invalid
	}
	switch tn.Kind {
	case ComponentType:
		// A component (or the element View) as a type: what it makes.
		return View
	case BasicType, ParamType:
		if len(t.Args) > 0 {
			c.errorf(t, diag.TypeArguments, "%s takes no type arguments", name)
		}
		return tn.Type
	case AliasType:
		c.resolveType(tn)
		if len(tn.TypeParams) != len(t.Args) {
			c.errorf(t, diag.TypeArguments, "%s takes %s", name, plural(len(tn.TypeParams), "type argument", "type arguments"))
			return Invalid
		}
		s := Subst{}
		for i, a := range t.Args {
			s[tn.TypeParams[i]] = c.typeExpr(a)
		}
		if tn.Type == nil {
			return Invalid
		}
		return s.Apply(tn.Type)
	}
	c.resolveType(tn)
	if len(tn.TypeParams) != len(t.Args) {
		if len(t.Args) == 0 {
			c.errorf(t, diag.TypeArguments, "%s is generic: give its types, %s<…>", name, name)
		} else {
			c.errorf(t, diag.TypeArguments, "%s takes %s", name, plural(len(tn.TypeParams), "type argument", "type arguments"))
		}
		return Invalid
	}
	n := &Named{Obj: tn}
	for _, a := range t.Args {
		n.Args = append(n.Args, c.typeExpr(a))
	}
	for i, tp := range tn.TypeParams {
		// Once the package's types are whole: a declaration's types are
		// read before the interfaces they name may be.
		at, arg := t.Args[i], n.Args[i]
		c.laterChecks = append(c.laterChecks, func() { c.checkConstraints(at, name, tp, arg) })
	}
	return n
}

func joinPath(p []*syntax.Ident) string {
	var s []string
	for _, x := range p {
		s = append(s, x.Name)
	}
	return strings.Join(s, ".")
}

// suggest names a close match for a misspelled name: " (did you mean
// count?)".
func (c *Checker) suggest(name string) string {
	best, bestD := "", 3
	seen := map[string]bool{}
	// A nearer scope's name wins a tie; in one scope, the first in
	// order does (its names are a map's: the same suggestion each run).
	try := func(s *Scope) {
		bestHere := ""
		s.forEachLocal(func(n string, _ Object) {
			if seen[n] {
				return
			}
			seen[n] = true
			if d := editDistance(name, n); d < len(name) && (d < bestD || d == bestD && bestHere != "" && n < bestHere) {
				best, bestD, bestHere = n, d, n
			}
		})
	}
	for s := c.scope; s != nil; s = s.parent {
		try(s)
	}
	if c.scope == nil {
		for s := c.pkg.Scope; s != nil; s = s.parent {
			try(s)
		}
	}
	// Another language's name for it, over a name that's only alike
	// (VStack is Column, not the navigation's Stack); a slip of one
	// letter in a name of a value is likelier the program's own.
	if bestD > 1 || name[0] >= 'A' && name[0] <= 'Z' {
		if help := habitName(name); help != "" {
			return help
		}
	}
	if best != "" {
		return " (did you mean " + best + "?)"
	}
	return ""
}

func editDistance(a, b string) int {
	if a == b {
		return 0
	}
	if len(a) > 32 || len(b) > 32 {
		return 99
	}
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if strings.EqualFold(a[i-1:i], b[j-1:j]) {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}

// typeParams declares a declaration's type parameters in the current
// scope.
func (c *Checker) typeParams(list []*syntax.TypeParam) []*TypeParam {
	var out []*TypeParam
	for i, tp := range list {
		p := &TypeParam{Name: tp.Name.Name, Index: i, id: c.nextTP}
		c.nextTP++
		tn := &TypeName{object: object{p.Name, tp.Name.Start}, Kind: ParamType, Type: p, resolved: true}
		p.obj = tn
		c.info.Defs[tp.Name] = tn
		c.scope.Insert(tn)
		out = append(out, p)
	}
	// The constraints once every parameter is declared: one may name
	// another (T: Container<U>).
	for i, tp := range list {
		c.constraints(out[i], tp.Constraints)
	}
	return out
}

// constraints reads a type parameter's constraints: the built-in ones
// (Equatable, Comparable, Hashable) and the program's interfaces.
func (c *Checker) constraints(p *TypeParam, list []syntax.Type) {
	var written []string
	for _, ct := range list {
		if nt, ok := ct.(*syntax.NamedType); ok && len(nt.Path) == 1 && len(nt.Args) == 0 {
			switch n := nt.Path[0].Name; n {
			case "Equatable", "Comparable", "Hashable":
				if !p.Has(n) {
					p.Builtins = append(p.Builtins, n)
				}
				written = append(written, n)
				continue
			}
		}
		t := c.typeExpr(ct)
		n, ok := t.(*Named)
		switch {
		case IsInvalid(t):
			continue
		case !ok || n.Obj.Kind != InterfaceType:
			c.errorf(ct, diag.InvalidConformance, "a type parameter's constraint is an interface, Equatable, Comparable or Hashable, not %s", typeString(t))
			continue
		case n.Obj.Native:
			c.errorf(ct, diag.InvalidConformance, "%s is a platform interface: its platforms' code implements it, and no type of the program has it", n.Obj.name)
			continue
		}
		p.Ifaces = append(p.Ifaces, n)
		written = append(written, typeString(n))
	}
	p.written = strings.Join(written, " & ")
}

// unparenType is t without the parentheses around it: (T) is T.
func unparenType(t syntax.Type) syntax.Type {
	for {
		tt, ok := t.(*syntax.TupleType)
		if !ok || len(tt.Elems) != 1 {
			return t
		}
		t = tt.Elems[0]
	}
}
