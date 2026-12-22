package effects

import (
	"go/ast"
	"go/token"
	"go/types"

	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/ssa"

	"github.com/anicoll/alloy/internal/flow"
	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/summary"
)

// RetainingImplementer returns a method in the program with the shape of
// io.Reader.Read or io.Writer.Write that may keep the slice it is given; nil
// when there is none. Such a method falsifies the io no-retain contract, so
// callers must not assume it. Both names count whichever one is being called:
// a Read may hand its slice to a Write (io.TeeReader) and the reverse. It
// matches by name and signature, not by interface, which only declines more.
//
// It reads every method declared outside the standard library whose body was
// built, including those no static call reaches (the flow graph does not hold
// them). Methods without a built body are not seen: the contract is all there
// is for them.
func RetainingImplementer(g *flow.Graph) *ssa.Function {
	var found *ssa.Function
	packages.Visit(g.Prog.Packages, nil, func(p *packages.Package) {
		if g.Prog.OriginOf(p.PkgPath).Class == load.OriginStdlib {
			return
		}
		for _, f := range p.Syntax {
			for _, d := range f.Decls {
				fd, ok := d.(*ast.FuncDecl)
				if !ok || fd.Recv == nil || (fd.Name.Name != "Read" && fd.Name.Name != "Write") {
					continue
				}
				obj, ok := p.TypesInfo.Defs[fd.Name].(*types.Func)
				if !ok {
					continue
				}
				fn := g.Prog.SSA.FuncValue(obj)
				if fn == nil || len(fn.Blocks) == 0 || len(fn.Params) != 2 {
					continue
				}
				if _, ok := summary.IOContract(fn.Name(), fn.Signature); !ok {
					continue
				}
				if keepsSlice(fn.Params[1], map[ssa.Value]bool{}) && (found == nil || fn.String() < found.String()) {
					found = fn
				}
			}
		}
	})
	return found
}

// keepsSlice reports whether v, a reference to a caller's slice, may outlive
// the call. Only uses that plainly cannot keep it are accepted. Handing it to
// another Read or Write through an interface is accepted: that implementation
// is checked here in its own right.
func keepsSlice(v ssa.Value, seen map[ssa.Value]bool) bool {
	if seen[v] {
		return false
	}
	seen[v] = true
	refs := v.Referrers()
	if refs == nil {
		return false
	}
	for _, ins := range *refs {
		switch x := ins.(type) {
		case *ssa.DebugRef:
		case *ssa.UnOp:
			if x.Op != token.MUL {
				return true
			}
		case *ssa.Store:
			if x.Val == v {
				return true
			}
		case *ssa.BinOp:
		case *ssa.Slice, *ssa.IndexAddr, *ssa.Phi, *ssa.ChangeType:
			if keepsSlice(x.(ssa.Value), seen) {
				return true
			}
		case *ssa.Convert:
			if b, ok := x.Type().Underlying().(*types.Basic); !ok || b.Kind() != types.String {
				return true
			}
		case *ssa.Call:
			if callKeeps(x.Common(), v, seen) {
				return true
			}
		default:
			return true
		}
	}
	return false
}

func callKeeps(c *ssa.CallCommon, v ssa.Value, seen map[ssa.Value]bool) bool {
	if c.Value == v {
		return true
	}
	for i, arg := range c.Args {
		if arg != v {
			continue
		}
		if c.IsInvoke() {
			sig, _ := c.Method.Type().(*types.Signature)
			if _, ok := summary.IOContract(c.Method.Name(), sig); !ok || i != 0 {
				return true
			}
			continue
		}
		if b, ok := c.Value.(*ssa.Builtin); ok {
			if eff, ok := summary.Builtin(b.Name(), i, len(c.Args)); !ok || eff.Retain {
				return true
			}
			continue
		}
		callee := c.StaticCallee()
		if callee == nil {
			return true
		}
		if _, ok := summary.Package(callee.String()); ok {
			continue
		}
		// A returned alias shows up as a Return in the callee, which
		// keepsSlice rejects.
		if len(callee.Blocks) == 0 || i >= len(callee.Params) || keepsSlice(callee.Params[i], seen) {
			return true
		}
	}
	return false
}
