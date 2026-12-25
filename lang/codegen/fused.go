package codegen

import (
	"github.com/anicoll/alloy/lang/mir"
	"github.com/anicoll/alloy/lang/types"
)

// Products that are added or subtracted in the same expression become
// llvm.fmuladd, as in clang. The contract flag alone isn't enough: LLVM merges
// equal products first (the x*x of `x*x + y*y` and `x*x - y*y`), and a product
// used twice is then no longer fused, which makes a loop carrying the sum wait
// for a multiplication and an addition instead of one fused operation.

// product is the LLVM operands of a float multiplication.
type product struct{ x, y string }

// noteProduct remembers that dst holds x*y until the end of the MIR block, if
// dst is a temporary of an expression.
func (e *fn) noteProduct(dst mir.Place, r *mir.Binary, x, y string) {
	l := dst.Local
	if r.Op == "*" && r.X.Type.IsFloat() && len(dst.Proj) == 0 && e.f.Locals[l].Name == "" &&
		int(l) > e.f.NParams && e.sets[l] == 1 && !e.taken[l] {
		if e.products == nil {
			e.products = map[mir.LocalID]product{}
		}
		e.products[l] = product{x, y}
	}
}

// fused emits x+y or x-y as a fused operation if one side is a product.
func (e *fn) fused(r *mir.Binary, x, y string) (string, bool) {
	if r.Op != "+" && r.Op != "-" {
		return "", false
	}
	of := func(o mir.Operand) (product, bool) {
		if o.Kind == mir.OpConst || len(o.Place.Proj) != 0 {
			return product{}, false
		}
		p, ok := e.products[o.Place.Local]
		return p, ok
	}
	ty := e.g.regTy(r.X.Type)
	neg := func(v string) string {
		if r.Op == "+" {
			return v
		}
		return e.val("fneg contract %s %s", ty, v)
	}
	var a, b, c string
	if p, ok := of(r.X); ok {
		a, b, c = p.x, p.y, neg(y)
	} else if p, ok := of(r.Y); ok {
		a, b, c = neg(p.x), p.y, x
	} else {
		return "", false
	}
	suffix := "f64"
	if r.X.Type.Kind == types.Float32 {
		suffix = "f32"
	}
	f := e.g.intrinsic("llvm.fmuladd."+suffix, ty, ty+", "+ty+", "+ty)
	return e.val("call contract %s %s(%s %s, %s %s, %s %s)", ty, f, ty, a, ty, b, ty, c), true
}
