package driver

import (
	"io"
	"strings"
	"time"

	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/check"
	"github.com/anicoll/alloy/hir"
	"github.com/anicoll/alloy/mir"
)

// Lent is what a function borrows and keeps.
type Lent struct {
	Says []string // "borrows src", "p keeps src"
	// Some is set for a generic function, one with a parameter of an interface
	// type included. Says goes by the types that the package uses it with.
	Some bool
}

// Lends says of the functions of the package in dir, by where they are
// declared, what their results borrow and what they keep of their arguments.
// A generic function that the package doesn't use
// itself is left out, as nothing is worked out for it. Errors in the package
// are printed to errs.
func Lends(dir string, errs io.Writer) (map[ast.Pos]Lent, error) {
	lends, _, err := Document(dir, errs)
	return lends, err
}

// Document is Lends and, in the same pass, what each function of the package
// was found to reach of the system.
func Document(dir string, errs io.Writer) (map[ast.Pos]Lent, map[ast.Pos]check.FuncUse, error) {
	var uses map[ast.Pos]check.FuncUse
	p, err := frontend(&Options{Input: dir, keep: true, funcUses: &uses, Stdout: io.Discard, Stderr: errs}, &timer{last: time.Now()}, stageCheck)
	if err != nil {
		return nil, nil, err
	}
	all := map[ast.Pos]*mir.Func{} // with what every instance of a generic function lends
	for _, f := range p.Funcs {
		if f.Lends == nil || f.Lends.Written || f.IsClosure || f.Extern {
			continue
		}
		g := all[f.Pos]
		if g == nil {
			all[f.Pos] = f
			continue
		}
		// Two functions at one place (a go or defer body, say) may lend
		// through different numbers of locals: only the parts both have
		// can be merged, the rest is left out rather than indexing past.
		for i := range f.Lends.Result {
			if i >= len(g.Lends.Result) {
				break
			}
			g.Lends.Result[i] |= f.Lends.Result[i]
			if i >= len(f.Lends.Store) || i >= len(g.Lends.Store) {
				continue
			}
			for j := range f.Lends.Store[i] {
				if j < len(g.Lends.Store[i]) {
					g.Lends.Store[i][j] |= f.Lends.Store[i][j]
				}
			}
		}
	}
	out := map[ast.Pos]Lent{}
	for pos, f := range all {
		out[pos] = Lent{lends(f), strings.Contains(f.Sym, "[")}
	}
	return out, uses, nil
}

func lends(f *mir.Func) []string {
	list := func(parts []hir.Part) string {
		var out []string
		for i, p := range parts {
			if i+1 >= len(f.Locals) {
				continue
			}
			l := f.Locals[i+1]
			switch p {
			case hir.Itself:
				out = append(out, l.Name)
			case hir.Inside:
				out = append(out, "what "+l.Name+" borrows")
			case hir.Itself | hir.Inside:
				out = append(out, l.Name+" and what it borrows")
			}
		}
		return strings.Join(out, ", ")
	}
	var out []string
	if s := list(f.Lends.Result); s != "" {
		out = append(out, "borrows "+s)
	}
	for i, parts := range f.Lends.Store {
		if i+1 >= len(f.Locals) {
			continue
		}
		if s := list(parts); s != "" {
			out = append(out, f.Locals[i+1].Name+" keeps "+s)
		}
	}
	return out
}
