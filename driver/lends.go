package driver

import (
	"io"
	"slices"
	"strings"
	"time"

	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/hir"
	"github.com/anicoll/alloy/mir"
	"github.com/anicoll/alloy/types"
)

// Lends says of the functions of the package in dir, by where they are
// declared, what their results borrow and what they keep of their arguments:
// "borrows src", "p keeps src". Functions of which there is nothing to say are
// left out, and so are generic functions that the package doesn't use itself.
func Lends(dir string) (map[ast.Pos][]string, error) {
	p, err := frontend(&Options{Input: dir, all: true, Stdout: io.Discard, Stderr: io.Discard}, &timer{last: time.Now()}, stageCheck)
	if err != nil {
		return nil, err
	}
	out := map[ast.Pos][]string{}
	for _, f := range p.Funcs {
		if f.Lends == nil || f.Lends.Written || f.IsClosure || f.Extern {
			continue
		}
		for _, l := range lends(f) { // of any instance of a generic function
			if !slices.Contains(out[f.Pos], l) {
				out[f.Pos] = append(out[f.Pos], l)
			}
		}
	}
	return out, nil
}

func lends(f *mir.Func) []string {
	list := func(parts []hir.Part) string {
		var out []string
		for i, p := range parts {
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
	if s := list(f.Lends.Result); s != "" && f.Locals[0].Type.Kind != types.Void {
		out = append(out, "borrows "+s)
	}
	for i, parts := range f.Lends.Store {
		if s := list(parts); s != "" {
			out = append(out, f.Locals[i+1].Name+" keeps "+s)
		}
	}
	return out
}
