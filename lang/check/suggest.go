package check

import (
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/anicoll/alloy/lang/ast"
	"github.com/anicoll/alloy/lang/types"
)

// "did you mean" for misspelled names.

// distance counts the insertions, removals, changes and swaps of neighbouring
// letters between two words, ignoring case.
func distance(a, b string) int {
	x, y := []rune(strings.ToLower(a)), []rune(strings.ToLower(b))
	d := make([][]int, len(x)+1)
	for i := range d {
		d[i] = make([]int, len(y)+1)
		d[i][0] = i
	}
	for j := range d[0] {
		d[0][j] = j
	}
	for i := 1; i <= len(x); i++ {
		for j := 1; j <= len(y); j++ {
			cost := 1
			if x[i-1] == y[j-1] {
				cost = 0
			}
			d[i][j] = min(d[i-1][j]+1, d[i][j-1]+1, d[i-1][j-1]+cost)
			if i > 1 && j > 1 && x[i-1] == y[j-2] && x[i-2] == y[j-1] {
				d[i][j] = min(d[i][j], d[i-2][j-2]+1)
			}
		}
	}
	return d[len(x)][len(y)]
}

// closest is the candidate near enough to name to be what was meant, or "".
func closest(name string, candidates []string) string {
	n := utf8.RuneCountInString(name)
	limit := 1
	switch {
	case n < 3:
		limit = 0
	case n > 5:
		limit = 2
	}
	sort.Strings(candidates)
	best, score := "", limit+1
	for _, c := range candidates {
		if c == name || strings.HasPrefix(c, "__") {
			continue
		}
		if d := distance(name, c); d < score {
			best, score = c, d
		}
	}
	return best
}

// suggestName finds the name in scope that was probably meant. A local variable
// that is suggested counts as used, so that it isn't reported too.
func (f *fn) suggestName(name string) string {
	var names []string
	locals := map[string]*variable{}
	for g := f; g != nil; g = g.parent {
		for s := g.scope; s != nil; s = s.up {
			for n, v := range s.vars {
				names = append(names, n)
				if locals[n] == nil {
					locals[n] = v
				}
			}
			for n := range s.konst {
				names = append(names, n)
			}
		}
	}
	add := func(p *pkg, exportedOnly bool) {
		if p == nil {
			return
		}
		for n, o := range p.objs {
			if _, isType := o.(*typeObj); !isType && (!exportedOnly || !strings.HasPrefix(n, "__")) {
				names = append(names, n)
			}
		}
	}
	add(f.pkg, false)
	add(f.c.prelude, true)
	for n := range builtins {
		names = append(names, n)
	}
	if f.file != nil {
		for n := range f.file.imports {
			names = append(names, n)
		}
	}
	names = append(names, "true", "false", "None", "Some", "Ok", "Err")
	s := closest(name, names)
	if v := locals[s]; v != nil {
		v.used = true
	}
	return s
}

// packageMembers lists what "pkg." can be followed by.
func packageMembers(p *pkg) []string {
	var names []string
	for n := range p.objs {
		if exported(n) {
			names = append(names, n)
		}
	}
	if p.path == "fmt" && p.kind == pkgStd {
		for n := range fmtFuncs {
			names = append(names, n)
		}
	}
	return names
}

func (c *checker) suggestType(s *tscope, pkgName, name string) string {
	var names []string
	add := func(p *pkg) {
		for n, o := range p.objs {
			if _, ok := o.(*typeObj); ok {
				names = append(names, n)
			}
		}
	}
	if pkgName != "" {
		if im := s.file.imports[pkgName]; im != nil {
			add(im.pkg)
			if n := closest(name, names); n != "" {
				return pkgName + "." + n
			}
		}
		return ""
	}
	if s.pkg != nil {
		add(s.pkg)
	}
	add(c.prelude)
	for n := range basicKinds {
		names = append(names, n)
	}
	return closest(name, names)
}

// memberNames lists the fields and methods of values of type t.
func (f *fn) memberNames(t *types.Type) []string {
	var names []string
	for t.Kind == types.Ref || t.Kind == types.Box {
		t = t.Elem
	}
	if t.Kind == types.Struct {
		for _, fd := range t.Named.Fields {
			names = append(names, fd.Name)
		}
	}
	if info := f.c.ifaces[t]; info != nil {
		for _, m := range info.decl.Methods {
			names = append(names, m.Name)
		}
	}
	for n := range f.c.methods {
		if !slices.Contains(names, n) && f.hasMember(t, n) {
			names = append(names, n)
		}
	}
	return names
}

// nilComparison explains x == nil and x != nil.
func (f *fn) nilComparison(e *ast.Binary) *opd {
	if e.Op != "==" && e.Op != "!=" {
		return nil
	}
	isNil := func(x ast.Expr) bool {
		id, ok := x.(*ast.Ident)
		return ok && id.Name == "nil" && !f.hasVar("nil")
	}
	x := e.X
	if isNil(x) {
		x = e.Y
	} else if !isNil(e.Y) {
		return nil
	}
	var o *opd
	f.quietly(func() { o = f.expr(x, nil) })
	r := f.bad(e.Pos, "there is no nil to compare with")
	help := "a value is never missing unless its type says so: an Option[T] is taken apart with if Some(v) := x { .. }, a Result[T] with match or ?"
	if o != nil && !o.isBad(f.c) && o.t != nil {
		t := o.t
		for t.Kind == types.Ref {
			t = t.Elem
		}
		name := exprString(x)
		switch {
		case f.c.isPrelude(t, "Result"):
			help = "errors come in a Result: v := " + name + "? passes one on, and match " + name + " { Ok(v) => .., Err(e) => .. } handles it"
		case f.c.isPrelude(t, "Option"):
			help = "write if Some(v) := " + name + " { .. }, or " + name + ".is_none()"
		case f.c.isPrelude(t, "error"):
			help = "return a Result[T] instead of (T, error): then v := f()? passes the error on, and match f() { Ok(v) => .., Err(e) => .. } handles it"
		default:
			help = "a " + f.c.ts(t) + " is always there; for one that may be absent use Option[" + f.c.ts(t) + "]"
		}
	}
	return r.help(f, help)
}

// mismatchHelp suggests a way out of using a t where a w is wanted.
func (c *checker) mismatchHelp(t, w *types.Type) string {
	switch {
	case t.Kind == types.String && w.IsNumber():
		return "read the number from the text with strconv.Atoi or strconv.ParseFloat, which return a Result"
	case t.IsNumber() && w.Kind == types.String:
		return "turn the number into text with strconv.Itoa(n) or fmt.Sprintf(\"%v\", n)"
	}
	return ""
}
