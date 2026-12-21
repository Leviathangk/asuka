package check

import (
	"maps"
	"sync"

	"github.com/egoist/asuka/lang/prelude"
	"github.com/egoist/asuka/lang/syntax"
)

type preludeSnapshot struct {
	fset     *syntax.FileSet
	universe *Scope
	prelude  *Package
	info     *Info
	jsonAST  *syntax.SourceFile
}

var (
	preludeOnce sync.Once
	preludeSnap *preludeSnapshot
)

func getPrelude() *preludeSnapshot {
	preludeOnce.Do(func() {
		fset := syntax.NewFileSet()
		u := buildUniverse()
		c := &Checker{
			fset:      fset,
			info:      newInfo(),
			errLines:  map[string]bool{},
			std:       map[string]*Package{},
			resolving: map[any]bool{},
			chained:   map[syntax.Expr]bool{},
			sigs:      map[*Method]parsedSig{},
			fsigs:     map[*RuntimeFunc]parsedSig{},
			universe:  u,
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
		c.prelude.Scope = NewScope(u)
		c.checkFiles(c.prelude, files, nil)
		for alias, name := range map[string]string{shaderElement: "Shader", shaderUniform: "Uniform", shaderColor: "colorUniform", shaderEffect: "ShaderEffect"} {
			if o := c.prelude.Scope.Lookup(name); o != nil {
				c.prelude.Scope.InsertAs(alias, o)
			}
		}
		jsrc := prelude.StdJSON()
		jf, _ := syntax.ParseFile(fset, jsrc.Name, jsrc.Text)
		preludeSnap = &preludeSnapshot{
			fset:     fset,
			universe: u,
			prelude:  c.prelude,
			info:     c.info,
			jsonAST:  jf,
		}
	})
	return preludeSnap
}

// SeedFileSet adds the immutable pre-parsed prelude files to an empty
// FileSet so NewChecker can reuse the cached checked prelude directly.
func SeedFileSet(fset *syntax.FileSet) {
	if fset == nil {
		return
	}
	fset.IncludeBase(getPrelude().fset)
}

func cloneInfoFrom(src *Info) *Info {
	dst := newInfo()
	if len(src.Types) > 0 {
		dst.Types = maps.Clone(src.Types)
	}
	if len(src.Uses) > 0 {
		dst.Uses = maps.Clone(src.Uses)
	}
	if len(src.Defs) > 0 {
		dst.Defs = maps.Clone(src.Defs)
	}
	if len(src.Calls) > 0 {
		dst.Calls = maps.Clone(src.Calls)
	}
	if len(src.Selections) > 0 {
		dst.Selections = maps.Clone(src.Selections)
	}
	if len(src.Convs) > 0 {
		dst.Convs = maps.Clone(src.Convs)
	}
	if len(src.Ctxs) > 0 {
		dst.Ctxs = maps.Clone(src.Ctxs)
	}
	if len(src.Cases) > 0 {
		dst.Cases = maps.Clone(src.Cases)
	}
	if len(src.FieldPats) > 0 {
		dst.FieldPats = maps.Clone(src.FieldPats)
	}
	if len(src.TypeTests) > 0 {
		dst.TypeTests = maps.Clone(src.TypeTests)
	}
	if len(src.Catches) > 0 {
		dst.Catches = maps.Clone(src.Catches)
	}
	if len(src.Fors) > 0 {
		dst.Fors = maps.Clone(src.Fors)
	}
	if len(src.Elements) > 0 {
		dst.Elements = maps.Clone(src.Elements)
	}
	if len(src.Matches) > 0 {
		dst.Matches = maps.Clone(src.Matches)
	}
	if len(src.ValueItems) > 0 {
		dst.ValueItems = maps.Clone(src.ValueItems)
	}
	if len(src.Lets) > 0 {
		dst.Lets = maps.Clone(src.Lets)
	}
	if len(src.Expected) > 0 {
		dst.Expected = maps.Clone(src.Expected)
	}
	if len(src.Operators) > 0 {
		dst.Operators = maps.Clone(src.Operators)
	}
	if len(src.Negations) > 0 {
		dst.Negations = maps.Clone(src.Negations)
	}
	if len(src.AssignOps) > 0 {
		dst.AssignOps = maps.Clone(src.AssignOps)
	}
	if len(src.ImplicitSelf) > 0 {
		dst.ImplicitSelf = maps.Clone(src.ImplicitSelf)
	}
	return dst
}
