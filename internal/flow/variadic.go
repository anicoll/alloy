package flow

import (
	"go/ast"
	"go/token"
	"go/types"

	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/ssa"

	"github.com/anicoll/alloy/internal/load"
)

// variadicLine returns the line that the compiler gives to the array behind
// the variadic arguments of a call, if instr allocates one and pos, where
// go/ssa puts it, is on another line. go/ssa takes the closing parenthesis of
// the call and the compiler the opening one. See variadicCalls for the calls
// that are left out.
func (g *Graph) variadicLine(instr ssa.Instruction, pos token.Position) int {
	a, ok := instr.(*ssa.Alloc)
	if !ok || a.Comment != "varargs" || g.Prog == nil || g.Prog.SSA == nil {
		return 0
	}
	g.openingsOnce.Do(func() { g.openings = variadicCalls(g.Prog) })
	if line := g.openings[a.Pos()]; line != pos.Line {
		return line
	}
	return 0
}

// variadicCalls maps the closing parenthesis of each call to the line of the
// opening one. Three kinds of calls are left out, because the samples there
// are not theirs, or not only theirs:
//   - The array of a deferred call is made when the function returns, and
//     charged to the line of the return or of the closing brace.
//   - So a call that opens on such a line shares it with the deferred one.
//   - The array of a go statement is made in a new goroutine, and its samples
//     name no function. The line has the closure that the statement makes.
func variadicCalls(prog *load.Program) map[token.Pos]int {
	out := map[token.Pos]int{}
	line := func(p token.Pos) int { return prog.SSA.Fset.Position(p).Line }
	packages.Visit(prog.Packages, nil, func(p *packages.Package) {
		if p.TypesInfo == nil {
			return
		}
		// function reads one body, and then those of the literals in it.
		var function func(body *ast.BlockStmt)
		function = func(body *ast.BlockStmt) {
			calls := map[token.Pos]int{}
			apart := map[*ast.CallExpr]bool{}
			returns := map[int]bool{line(body.Rbrace): true}
			deferred := false
			ast.Inspect(body, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.FuncLit:
					function(n.Body)
					return false
				case *ast.ReturnStmt:
					returns[line(n.Return)] = true
				case *ast.GoStmt:
					apart[n.Call] = true
				case *ast.DeferStmt:
					apart[n.Call] = true
					if t := p.TypesInfo.TypeOf(n.Call.Fun); t != nil {
						sig, ok := t.Underlying().(*types.Signature)
						deferred = deferred || ok && sig.Variadic()
					}
				case *ast.CallExpr:
					if !apart[n] {
						calls[n.Rparen] = line(n.Lparen)
					}
				}
				return true
			})
			for end, start := range calls {
				if !deferred || !returns[start] {
					out[end] = start
				}
			}
		}
		for _, f := range p.Syntax {
			ast.Inspect(f, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.FuncDecl:
					if n.Body != nil {
						function(n.Body)
					}
					return false
				case *ast.FuncLit: // in a package variable
					function(n.Body)
					return false
				case *ast.CallExpr:
					out[n.Rparen] = line(n.Lparen)
				}
				return true
			})
		}
	})
	return out
}
