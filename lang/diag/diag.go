// Package diag collects compiler errors.
package diag

import (
	"fmt"
	"io"
	"sort"

	"github.com/anicoll/alloy/lang/ast"
)

type Diag struct {
	Pos  ast.Pos
	Msg  string
	Help string
}

type List struct{ Diags []Diag }

func (l *List) Errorf(pos ast.Pos, format string, args ...any) *Diag {
	l.Diags = append(l.Diags, Diag{Pos: pos, Msg: fmt.Sprintf(format, args...)})
	return &l.Diags[len(l.Diags)-1]
}

func (l *List) HasErrors() bool { return len(l.Diags) > 0 }

// Print writes the errors in source order without duplicates.
func (l *List) Print(w io.Writer) {
	ds := append([]Diag(nil), l.Diags...)
	sort.SliceStable(ds, func(i, j int) bool {
		a, b := ds[i].Pos, ds[j].Pos
		if a.File != b.File {
			return a.File < b.File
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		return a.Col < b.Col
	})
	var last string
	for _, d := range ds {
		s := fmt.Sprintf("%s: error: %s\n", d.Pos, d.Msg)
		if d.Help != "" {
			s += "    help: " + d.Help + "\n"
		}
		if s != last {
			io.WriteString(w, s)
		}
		last = s
	}
}
