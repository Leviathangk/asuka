package check

import (
	"testing"

	"github.com/egoist/asuka/lang/prelude"
	"github.com/egoist/asuka/lang/syntax"
)

// What a hint says to write instead is there to write: the prelude's
// names, the elements' events and styles, the types' methods. (The hints
// that are a phrase: lang/compile's TestHabitHints.)
func TestHabitNames(t *testing.T) {
	universe := NewChecker(syntax.NewFileSet()).universe
	keyword := map[string]bool{"none": true, "true": true, "false": true, "self": true}
	for _, e := range prelude.Elements {
		keyword[e.Name] = true
	}
	for from, to := range nameRenames {
		if !keyword[to] && universe.Lookup(to) == nil {
			t.Errorf("%s: there's no %s", from, to)
		}
		if keyword[from] || universe.Lookup(from) != nil {
			t.Errorf("%s is Asuka's own", from)
		}
	}
	events, props := map[string]bool{}, map[string]bool{}
	for _, e := range prelude.Elements {
		for _, v := range e.Events {
			events[v.Name] = true
		}
		for _, k := range e.Keys {
			props[k.Name] = true
		}
	}
	for from, to := range eventRenames {
		if !events[to] {
			t.Errorf("on%s: no element has the event %s", from, to)
		}
	}
	for from, to := range propRenames {
		if !isStyleKey(to) && !props[to] {
			t.Errorf("%s: there's no %s", from, to)
		}
		if isStyleKey(from) {
			t.Errorf("%s is Asuka's own", from)
		}
	}
	methods := map[string]bool{}
	for _, ty := range []Type{String, &Array{Int}} {
		for _, m := range methodNames(ty) {
			methods[m] = true
		}
	}
	for from, to := range methodRenames {
		if !methods[to] {
			t.Errorf("%s: no method %s", from, to)
		}
	}
}
