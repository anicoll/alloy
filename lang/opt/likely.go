package opt

import (
	"strings"

	"github.com/anicoll/alloy/lang/mir"
	"github.com/anicoll/alloy/lang/own/flow"
	"github.com/anicoll/alloy/lang/types"
)

// expectSuccess marks the arm of an if that makes an Err as unlikely, so that
// the path without errors falls through. It is a hint: it changes the order of
// the machine code, never what it does.
func expectSuccess(f *mir.Func) {
	g := flow.NewGraph(f)
	fails := func(b *mir.Block) bool {
		for n := 0; n < 4; n++ {
			for _, s := range b.Stmts {
				if a, ok := s.(*mir.Assign); ok {
					if x, ok := a.X.(*mir.Aggregate); ok && x.V == 1 && isResult(x.Type) {
						return true
					}
				}
			}
			t, ok := b.Term.(*mir.Goto)
			if !ok {
				return false
			}
			b = t.To
		}
		return false
	}
	for _, b := range g.Order {
		t, ok := b.Term.(*mir.If)
		if !ok || t.Likely != 0 {
			continue
		}
		switch x, y := fails(t.Then), fails(t.Else); {
		case x && !y:
			t.Likely = 2
		case y && !x:
			t.Likely = 1
		}
	}
}

func isResult(t *types.Type) bool {
	return t.Kind == types.Enum && strings.HasPrefix(t.Named.Name, "Result[")
}
