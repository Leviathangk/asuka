package check

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/asuka/lang/diag"
	"github.com/egoist/asuka/lang/prelude"
	"github.com/egoist/asuka/lang/syntax"
)

// The names other languages and frameworks have for what Asuka has
// under another: a name nobody declared that is one of them is answered
// with Asuka's, not with whatever in scope is spelled a little like it.
// The parser's half, for what isn't a name, is lang/syntax/habits.go.
// TestHabitNames checks that what these say to write is there.

// nameRenames are values, elements and functions under another name.
var nameRenames = map[string]string{
	"null": "none", "nil": "none", "undefined": "none", "None": "none", "NULL": "none", "nullptr": "none",
	"True": "true", "False": "false", "this": "self",
	"println": "print", "printf": "print", "puts": "print",
	"VStack": "Column", "LazyVStack": "Column", "HStack": "Row", "LazyHStack": "Row",
	"div": "View", "Div": "View", "Box": "View", "Container": "View", "Flex": "View",
	"LazyColumn": "List", "FlatList": "List", "ListView": "List", "SectionList": "List", "RecyclerView": "List",
	"ScrollView": "Scroll", "SingleChildScrollView": "Scroll",
	"TextInput": "TextField", "SecureField": "TextField", "TextEditor": "TextField",
	"Switch": "Toggle", "Checkbox": "Toggle", "TabView": "Tabs", "Modal": "Sheet",
	"ActivityIndicator": "ProgressRing", "CircularProgressIndicator": "ProgressRing", "Spinner": "ProgressRing",
}

const (
	stateHabit   = "a component's state is state count = 0, read as count and written count = 1"
	effectHabit  = "effect { … } runs as what it reads changes, and task { … } as the component starts"
	derivedHabit = "a component's let follows what it reads, let total = price * count"
	timerHabit   = "write task { await sleep(1s); … }, cancelled as its component goes"
	pressHabit   = "a view that's pressed is View { on press { … } }"
)

// nameHabits are what has no one name here, and how it's written.
var nameHabits = map[string]string{
	"useState": stateHabit, "createSignal": stateHabit, "useSignal": stateHabit, "remember": stateHabit, "mutableStateOf": stateHabit, "setState": stateHabit,
	"useEffect": effectHabit, "createEffect": effectHabit, "LaunchedEffect": effectHabit, "onMount": effectHabit,
	"useMemo": derivedHabit, "createMemo": derivedHabit, "derivedStateOf": derivedHabit, "computed": derivedHabit,
	"setTimeout": timerHabit, "setInterval": timerHabit,
	"TouchableOpacity": pressHabit, "Pressable": pressHabit, "GestureDetector": pressHabit, "InkWell": pressHabit,
	"ForEach":    "views for a list are for todo in todos key todo.id { … }",
	"ZStack":     "views over one another are a View's children with absolute: true",
	"Spacer":     "space between views is their container's gap, or grow: 1 on a View",
	"console":    "print(…) writes a line",
	"fetch":      "it's platform/http's, try await http.get(url) (import platform/http)",
	"JSON":       "it's std/json's, json.encode(v) and try json.decode(s) (import std/json)",
	"Math":       "min, max and abs are the language's, and the rest is std/math's, math.round(x) (import std/math)",
	"Date":       "clock.now() is platform/clock's, and dates are std/time's (import platform/clock)",
	"parseInt":   "write s.toInt(), an int or none",
	"parseFloat": "write s.toFloat(), a float or none",
	"len":        "write xs.count()",
}

// typeHabits are other languages' names of types, beside otherIntNames'.
var typeHabits = map[string]string{
	"number": "write int, or float", "Number": "write int, or float",
	"boolean": "write bool", "Boolean": "write bool", "Bool": "write bool",
	"String": "write string", "str": "write string",
	"Int": "write int", "Integer": "write int", "Long": "write int (64 bits)",
	"Float": "write float (64 bits)", "Double": "write float (64 bits)",
	"Array": "an array of T is [T]", "List": "an array of T is [T]", "Vec": "an array of T is [T]", "ArrayList": "an array of T is [T]",
	"Map": "a map from K to V is [K: V]", "Record": "a map from K to V is [K: V]", "Dictionary": "a map from K to V is [K: V]", "HashMap": "a map from K to V is [K: V]", "dict": "a map from K to V is [K: V]",
	"Promise": "an async fn's type is what it gives, async fn load() -> T", "Optional": "a T or none is T?", "Option": "a T or none is T?",
	"void": "a function that gives nothing has no ->", "Void": "a function that gives nothing has no ->", "Unit": "a function that gives nothing has no ->",
	"any": "a type parameter takes any type, fn first<T>(xs: [T]) -> T?", "Any": "a type parameter takes any type, fn first<T>(xs: [T]) -> T?",
}

// propRenames are elements' props and styles under another name.
var propRenames = map[string]string{
	"backgroundColor": "background", "borderRadius": "radius", "cornerRadius": "radius",
	"foregroundColor": "color", "textColor": "color", "fontColor": "color", "tint": "color",
	"spacing": "gap", "justifyContent": "justify", "mainAxisAlignment": "justify", "alignItems": "align", "crossAxisAlignment": "align", "alignment": "align",
	"flexDirection": "direction", "flexWrap": "wrap", "flex": "grow", "flexGrow": "grow", "flexShrink": "shrink",
	"alpha": "opacity", "textAlignment": "textAlign", "numberOfLines": "lines", "maxLines": "lines", "lineLimit": "lines",
	"borderWidth": "border", "accessibilityLabel": "label", "ariaLabel": "label", "boxShadow": "shadow",
}

// fontProps are what font: says together.
var fontProps = map[string]bool{"fontSize": true, "fontWeight": true, "fontFamily": true, "fontStyle": true, "textStyle": true}

// eventRenames are events under another name, after their on.
var eventRenames = map[string]string{
	"tap": "press", "click": "press", "pressed": "press", "tapGesture": "press", "longClick": "longPress",
	"changeText": "change", "valueChange": "change", "changed": "change", "checkedChange": "change", "input": "change",
	"submitEditing": "submit", "submitted": "submit",
}

// methodRenames are strings', arrays', maps' and optionals' methods
// under another name.
var methodRenames = map[string]string{
	"length": "count", "size": "count", "len": "count",
	"includes": "contains", "append": "push", "add": "push", "unshift": "pushFirst", "prepend": "pushFirst", "shift": "popFirst",
	"some": "any", "every": "all", "where": "filter", "firstWhere": "find", "findIndex": "index", "firstIndex": "index",
	"sort": "sorted", "sortBy": "sorted", "sortedBy": "sorted", "reverse": "reversed", "join": "joined", "fold": "reduce",
	"toUpperCase": "upper", "uppercased": "upper", "toUpper": "upper", "toLowerCase": "lower", "lowercased": "lower", "toLower": "lower",
	"startsWith": "hasPrefix", "startswith": "hasPrefix", "endsWith": "hasSuffix", "endswith": "hasSuffix",
	"strip": "trim", "trimmed": "trim", "substring": "slice", "substr": "slice", "replaceAll": "replace",
}

// errorHint is errorf with what suggest and its like give after the
// message: " (did you mean x?)", ": " and the help, or "".
func (c *Checker) errorHint(n syntax.Node, code *diag.Code, hint, format string, args ...any) {
	if help, ok := strings.CutPrefix(hint, ": "); ok {
		c.errorf(n, code, format+": %s", append(args, help)...)
		return
	}
	c.errorf(n, code, format+"%s", append(args, hint)...)
}

// habitName answers a name that's another language's: ": …" or " (did
// you mean x?)", "" for one that isn't.
func habitName(name string) string {
	if to := nameRenames[name]; to != "" {
		return " (did you mean " + to + "?)"
	}
	if help := nameHabits[name]; help != "" {
		return ": " + help
	}
	return ""
}

// habitProp answers name, a prop comp doesn't have, likewise.
func habitProp(comp *Component, name string) string {
	if rest, ok := strings.CutPrefix(name, "on"); ok && rest != "" {
		r, n := utf8.DecodeRuneInString(rest)
		if unicode.IsUpper(r) {
			event := string(unicode.ToLower(r)) + rest[n:]
			if to := eventRenames[event]; to != "" && comp.Members[event] == nil {
				event = to
			}
			if m := comp.Members[event]; m != nil && m.Kind == EventMember {
				return ": an event is handled with on, on " + event + " { … }"
			}
			if event == "press" || event == "longPress" {
				return ": put it in a View that takes the press, View { on " + event + " { … }; … }"
			}
		}
	}
	style := comp.Native && !(comp.Element != nil && comp.Element.NoStyle) || comp.styled > 0
	if fontProps[name] && style {
		return ": font says it all, font: .body, font: .title.bold() or font: Font(size: 18)"
	}
	if to := propRenames[name]; to != "" && (comp.Members[to] != nil || style && isStyleKey(to)) {
		return " (did you mean " + to + "?)"
	}
	// A control's value: the prop bind ties to a state.
	switch name {
	case "value", "checked", "isOn", "defaultValue":
		if e := comp.Element; e != nil {
			for _, k := range e.Keys {
				if k.Bind {
					return ": it's " + k.Name + ", and bind " + k.Name + ": x ties it to a state, both ways"
				}
			}
		}
	}
	return ""
}

func isStyleKey(name string) bool {
	for _, k := range prelude.Style {
		if k.Name == name {
			return true
		}
	}
	return false
}

// habitMethod answers name, a member t doesn't have, by those it has.
func habitMethod(t Type, name string) string {
	has := func(n string) bool {
		for _, m := range methodNames(t) {
			if m == n {
				return true
			}
		}
		return false
	}
	if to := methodRenames[name]; to != "" && has(to) {
		return " (did you mean " + to + "?)"
	}
	switch name {
	case "forEach":
		if has("map") {
			return ": write for x in xs { … }"
		}
	case "isNotEmpty":
		if has("isEmpty") {
			return ": write !xs.isEmpty()"
		}
	case "removeAll":
		if has("removeWhere") {
			return ": write clear(), or removeWhere(x => …)"
		}
	case "toString":
		return `: write "{x}"`
	}
	return ""
}
