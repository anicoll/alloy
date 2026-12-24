package flow

import (
	"go/ast"
	"go/token"

	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/ssa"
)

// variadicLine returns the line that the compiler gives to the array behind
// the variadic arguments of a call, if instr allocates one and pos, where
// go/ssa puts it, is on another line. go/ssa takes the closing parenthesis of
// the call and the compiler the opening one.
//
// A deferred call is left out: the compiler makes its array in a wrapper that
// runs when the function returns, and charges it to the line of the return or
// of the function's closing brace. That is not one line, so it stays unmatched.
func (g *Graph) variadicLine(instr ssa.Instruction, pos token.Position) int {
	a, ok := instr.(*ssa.Alloc)
	if !ok || a.Comment != "varargs" || g.Prog == nil || g.Prog.SSA == nil {
		return 0
	}
	g.openingsOnce.Do(func() { g.openings = variadicCalls(g.Prog.Packages) })
	open, ok := g.openings[a.Pos()]
	if !ok {
		return 0
	}
	if line := g.Prog.SSA.Fset.Position(open).Line; line != pos.Line {
		return line
	}
	return 0
}

// variadicCalls maps the closing parenthesis of each call to the opening one,
// except for deferred calls.
func variadicCalls(roots []*packages.Package) map[token.Pos]token.Pos {
	out := map[token.Pos]token.Pos{}
	packages.Visit(roots, nil, func(p *packages.Package) {
		for _, f := range p.Syntax {
			deferred := map[*ast.CallExpr]bool{}
			ast.Inspect(f, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.DeferStmt:
					deferred[n.Call] = true
				case *ast.CallExpr:
					if !deferred[n] {
						out[n.Rparen] = n.Lparen
					}
				}
				return true
			})
		}
	})
	return out
}
