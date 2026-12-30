package check

import (
	"cmp"
	"go/constant"
	"go/token"
	"math"
	"math/big"
	"strings"

	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/hir"
	"github.com/anicoll/alloy/types"
)

var binTokens = map[string]token.Token{"+": token.ADD, "-": token.SUB, "*": token.MUL, "/": token.QUO, "%": token.REM,
	"&": token.AND, "|": token.OR, "^": token.XOR, "&^": token.AND_NOT, "<<": token.SHL, ">>": token.SHR,
	"==": token.EQL, "!=": token.NEQ, "<": token.LSS, "<=": token.LEQ, ">": token.GTR, ">=": token.GEQ,
	"&&": token.LAND, "||": token.LOR}

func isComparison(op string) bool {
	switch op {
	case "==", "!=", "<", "<=", ">", ">=":
		return true
	}
	return false
}

// constExpr converts a constant to a type, reporting values that don't fit.
func (f *fn) constExpr(o *opd, want *types.Type) hir.Expr {
	c := f.c
	bad := func(why string) hir.Expr {
		if o.t != nil && o.t != want || why == "" {
			h := f.errf(o.pos, "cannot use %s as %s", f.describe(o), c.ts(want))
			if o.t != nil && o.t.IsNumber() && want.IsNumber() {
				h.Help = "convert it: " + c.ts(want) + "(" + orDefault(o.name, "x") + ")"
			} else if o.cv != nil && o.cv.Kind() == constant.String && want.IsNumber() {
				h.Help = c.mismatchHelp(c.tString, want)
			} else if c.isPrelude(want, "error") && o.cv.Kind() == constant.String {
				h.Help = "make an error: errorf(\"..\")"
			} else if c.isPrelude(want, "Option") {
				h.Help = "wrap it: Some(..)"
			} else if c.isPrelude(want, "Result") {
				h.Help = "wrap it: Ok(..)"
			}
		} else {
			f.errf(o.pos, "%s %s", constText(o.cv), why)
		}
		return c.badOpd(o.pos).x
	}
	if want == c.bad {
		return c.badOpd(o.pos).x
	}
	if o.t != nil && o.t != want && !(want.Kind == types.Ref && want.Elem == o.t) {
		return bad("")
	}
	mk := func(v any) hir.Expr { return &hir.Const{T: ht(want, o.pos), V: v} }
	k := want
	if k.Kind == types.Ref {
		k = k.Elem
	}
	switch {
	case k.Kind == types.String && o.cv.Kind() == constant.String:
		return mk(constant.StringVal(o.cv))
	case k.Kind == types.Bool && o.cv.Kind() == constant.Bool:
		return mk(constant.BoolVal(o.cv))
	case k.IsInt() && o.cv.Kind() != constant.String && o.cv.Kind() != constant.Bool:
		v := constant.ToInt(o.cv)
		if v.Kind() != constant.Int {
			return bad("is not a whole number, so it can't be a " + c.ts(k))
		}
		if !fits(v, k) {
			return bad("overflows " + c.ts(k))
		}
		if k.IsSigned() {
			n, _ := constant.Int64Val(v)
			return mk(n)
		}
		n, _ := constant.Uint64Val(v)
		return mk(n)
	case k.IsFloat() && o.cv.Kind() != constant.String && o.cv.Kind() != constant.Bool:
		var x float64
		if k.Kind == types.Float32 {
			y, _ := constant.Float32Val(o.cv)
			x = float64(y)
		} else {
			x, _ = constant.Float64Val(o.cv)
		}
		if math.IsInf(x, 0) {
			return bad("overflows " + c.ts(k))
		}
		return mk(x)
	}
	return bad("")
}

func constText(v constant.Value) string {
	s := v.ExactString()
	if v.Kind() == constant.Float || len(s) > 60 {
		s = v.String()
	}
	return "constant " + s
}

func fits(v constant.Value, t *types.Type) bool {
	x, ok := new(big.Int).SetString(v.ExactString(), 10)
	if !ok {
		return false
	}
	if t.IsSigned() {
		return x.BitLen() < t.Bits() || x.Sign() < 0 && new(big.Int).Not(x).BitLen() < t.Bits()
	}
	return x.Sign() >= 0 && x.BitLen() <= t.Bits()
}

// representable reports whether an untyped constant fits a type.
func (f *fn) representable(o *opd, t *types.Type) bool {
	switch o.cv.Kind() {
	case constant.String:
		return t.Kind == types.String
	case constant.Bool:
		return t.Kind == types.Bool
	}
	if t.IsFloat() {
		return true
	}
	v := constant.ToInt(o.cv)
	return t.IsInt() && v.Kind() == constant.Int
}

// typed gives an untyped constant type t and checks the value.
func (f *fn) typed(o *opd, t *types.Type) *opd {
	x := f.constExpr(o, t)
	if x.Type() == f.c.bad {
		return f.c.badOpd(o.pos)
	}
	r := *o
	r.t, r.ut = t, utNone
	switch v := x.(*hir.Const).V.(type) {
	case float64: // rounded to the type
		r.cv = constant.ToFloat(constant.MakeFloat64(v))
	case int64, uint64:
		r.cv = constant.ToInt(o.cv)
	}
	return &r
}

func (f *fn) literal(e *ast.BasicLit) *opd {
	switch e.Kind {
	case ast.StringLit:
		return konst(constant.MakeString(e.Str), utString, nil, e.Pos)
	case ast.RuneLit:
		return konst(constant.MakeInt64(int64(e.Rune)), utRune, nil, e.Pos)
	case ast.IntLit:
		if v := constant.MakeFromLiteral(e.Text, token.INT, 0); v.Kind() == constant.Int {
			return konst(v, utInt, nil, e.Pos)
		}
	case ast.FloatLit:
		if v := constant.MakeFromLiteral(e.Text, token.FLOAT, 0); v.Kind() == constant.Float || v.Kind() == constant.Int {
			return konst(constant.ToFloat(v), utFloat, nil, e.Pos)
		}
	}
	return f.bad(e.Pos, "invalid literal %s", e.Text)
}

// foldBinary computes an operation on two constants. ok is false if x and y
// don't go together.
func (f *fn) foldBinary(e *ast.Binary, x, y *opd) *opd {
	c := f.c
	op := e.Op
	pos := e.Pos
	if op == "<<" || op == ">>" {
		n, exact := constant.Uint64Val(constant.ToInt(y.cv))
		v := constant.ToInt(x.cv)
		if v.Kind() != constant.Int {
			return f.bad(pos, "%s can't be shifted", f.describe(x))
		}
		if constant.ToInt(y.cv).Kind() != constant.Int || !exact || n > 10000 {
			return f.bad(y.pos, "invalid shift count")
		}
		r := konst(constant.Shift(v, binTokens[op], uint(n)), x.ut, x.t, pos)
		if x.ut == utFloat {
			r.ut = utInt
		}
		return f.checkFit(r)
	}
	switch {
	case x.t == nil && y.t != nil:
		if x = f.typed(x, y.t); x.isBad(c) {
			return x
		}
	case y.t == nil && x.t != nil:
		if y = f.typed(y, x.t); y.isBad(c) {
			return y
		}
	}
	num := func(o *opd) bool { return o.cv.Kind() != constant.String && o.cv.Kind() != constant.Bool }
	if x.t != y.t || num(x) != num(y) || !num(x) && x.cv.Kind() != y.cv.Kind() {
		return f.bad(pos, "mismatched types in %s: %s and %s", exprString(e), f.describe(x), f.describe(y))
	}
	kind := x.cv.Kind()
	okOp := num(x) && op != "&&" && op != "||" || kind == constant.String && (op == "+" || isComparison(op)) ||
		kind == constant.Bool && (op == "&&" || op == "||" || op == "==" || op == "!=")
	if !okOp {
		return f.bad(pos, "operator %s doesn't work on %s", op, f.describe(x))
	}
	if isComparison(op) {
		return konst(constant.MakeBool(constant.Compare(x.cv, binTokens[op], y.cv)), utBool, nil, pos)
	}
	ut := max(x.ut, y.ut)
	isInt := x.t != nil && x.t.IsInt() || x.t == nil && ut <= utRune
	xv, yv := x.cv, y.cv
	tok := binTokens[op]
	if num(x) {
		if isInt {
			xv, yv = constant.ToInt(xv), constant.ToInt(yv)
		} else {
			switch op {
			case "%", "&", "|", "^", "&^":
				return f.bad(pos, "operator %s needs whole numbers", op)
			}
			xv, yv = constant.ToFloat(xv), constant.ToFloat(yv)
		}
		if (op == "/" || op == "%") && constant.Sign(yv) == 0 {
			return f.bad(y.pos, "division by zero")
		}
		if op == "/" && isInt {
			tok = token.QUO_ASSIGN // integer division
		}
	}
	r := konst(constant.BinaryOp(xv, tok, yv), ut, x.t, pos)
	if x.t != nil {
		r.ut = utNone
	}
	return f.checkFit(r)
}

// checkFit reports overflow of a typed constant and rounds floats.
func (f *fn) checkFit(o *opd) *opd {
	if o.cv.Kind() == constant.Unknown {
		return f.bad(o.pos, "constant is too large")
	}
	if o.t == nil {
		if o.cv.Kind() == constant.Int && constant.BitLen(o.cv) > 4096 {
			return f.bad(o.pos, "constant is too large")
		}
		return o
	}
	return f.typed(o, o.t)
}

func (f *fn) foldUnary(op string, x *opd, pos ast.Pos) *opd {
	r := *x
	r.pos, r.name = pos, ""
	switch op {
	case "!":
		if x.cv.Kind() == constant.Bool {
			r.cv = constant.UnaryOp(token.NOT, x.cv, 0)
			return &r
		}
	case "-", "+", "^":
		if x.cv.Kind() == constant.String || x.cv.Kind() == constant.Bool {
			break
		}
		if op == "^" {
			v := constant.ToInt(x.cv)
			if v.Kind() != constant.Int || x.t != nil && !x.t.IsInt() {
				break
			}
			bits := uint(0)
			if x.t != nil && !x.t.IsSigned() {
				bits = uint(x.t.Bits())
			}
			r.cv = constant.UnaryOp(token.XOR, v, bits)
			return f.checkFit(&r)
		}
		r.cv = constant.UnaryOp(map[string]token.Token{"-": token.SUB, "+": token.ADD}[op], x.cv, 0)
		return f.checkFit(&r)
	}
	return f.bad(pos, "operator %s doesn't work on %s", op, f.describe(x))
}

// convertConst is T(x) for a constant x, or nil if it isn't constant.
func (f *fn) convertConst(o *opd, t *types.Type, pos ast.Pos) *opd {
	num := o.cv.Kind() != constant.String && o.cv.Kind() != constant.Bool
	r := *o
	r.pos, r.name = pos, ""
	r.t, r.ut = nil, o.ut
	switch {
	case t.IsNumber() && num:
		if o.t != nil && o.t.IsFloat() && t.IsInt() || t.IsInt() && constant.ToInt(o.cv).Kind() != constant.Int {
			if constant.ToInt(o.cv).Kind() != constant.Int {
				return f.bad(pos, "%s would be cut off by the conversion to %s", constText(o.cv), f.c.ts(t))
			}
		}
		return f.typed(&r, t)
	case t.Kind == types.String && o.cv.Kind() == constant.String, t.Kind == types.Bool && o.cv.Kind() == constant.Bool:
		r.t, r.ut = t, utNone
		return &r
	}
	return nil
}

// constValue evaluates a package constant.
func (c *checker) constValue(o *constObj, pos ast.Pos) *opd {
	switch o.state {
	case 1:
		c.errf(o.d.Pos, "constant %s refers to itself", o.d.Name)
		o.state = 2
		o.val = c.badOpd(pos)
	case 0:
		o.state = 1
		f := c.constFn(tscope{pkg: o.pkg, file: o.file}, o.d.Pos, o.d.Name+" is not constant")
		v := f.constDecl(o.d)
		if o.state == 1 {
			o.val, o.state = v, 2
		}
	}
	return o.val
}

// constFn is where a constant expression is checked. It is no function, but a
// func literal or go written there needs one to hang from until it is refused.
func (c *checker) constFn(s tscope, pos ast.Pos, refusal string) *fn {
	return &fn{c: c, tscope: s, info: newInfo(), hf: &hir.Func{Sym: "const"}, konst: &konstExpr{pos, refusal}}
}

// konstExpr is where to say that a constant expression isn't one, and how.
type konstExpr struct {
	pos     ast.Pos
	refusal string
}

// inConst refuses a function in a constant expression. The compiler doesn't run
// one, and an array length is worked out before signatures are known.
func (f *fn) inConst() *opd {
	k := f.top().konst
	if k == nil {
		return nil
	}
	h := f.errf(k.pos, "%s", k.refusal)
	h.Help = "a const is worked out by the compiler; make this a local variable, or a function that returns it"
	return f.c.badOpd(k.pos)
}

func newInfo() *info {
	return &info{mutBind: map[*ast.BindPat]bool{}, capMut: map[capKey]bool{}, localCaps: map[*ast.FuncLit][]capKey{}, wraps: map[capKey]*ast.FuncLit{}, synth: map[any]*ast.FuncLit{}}
}

func (f *fn) constDecl(d *ast.ConstDecl) *opd {
	if d.Value == nil {
		return f.bad(d.Pos, "constant %s needs a value", d.Name)
	}
	old := f.iota
	n := d.Iota
	f.iota = &n
	defer func() { f.iota = old }()
	o := f.expr(d.Value, nil)
	if o.isBad(f.c) {
		return o
	}
	if o.cv == nil {
		if r, ok := f.constTable(d, o); ok {
			return r
		}
		h := f.errf(d.Pos, "%s is not constant", d.Name)
		if o.t != nil && !f.c.tableType(o.t) {
			h.Help = "a const can hold numbers, bools, strings, and arrays, lists, structs and tuples of them, not a " + f.c.ts(o.t)
			return f.c.badOpd(d.Pos)
		}
		h.Help = "a const is worked out by the compiler; make this a local variable, or a function that returns it"
		return f.c.badOpd(d.Pos)
	}
	if d.Type != nil {
		t := f.c.resolve(&f.tscope, d.Type)
		if t == f.c.bad {
			return f.c.badOpd(d.Pos)
		}
		o = f.typed(o, t)
	}
	r := *o
	r.name = d.Name
	return &r
}

// ---- source text for messages ----

func exprString(e ast.Expr) string {
	list := func(es []ast.Expr) string {
		var s []string
		for _, e := range es {
			s = append(s, exprString(e))
		}
		return strings.Join(s, ", ")
	}
	switch e := e.(type) {
	case nil:
		return ""
	case *ast.Ident:
		return cmp.Or(e.Source, e.Name)
	case *ast.BasicLit:
		if e.Kind == ast.StringLit && len(e.Text) == 0 {
			return "\"" + e.Str + "\""
		}
		return e.Text
	case *ast.Selector:
		return exprString(e.X) + "." + e.Name
	case *ast.Index:
		return exprString(e.X) + "[" + list(e.Args) + "]"
	case *ast.Slice:
		return exprString(e.X) + "[" + exprString(e.Lo) + ":" + exprString(e.Hi) + "]"
	case *ast.Call:
		return exprString(e.Fun) + "(" + list(e.Args) + ")"
	case *ast.Unary:
		return e.Op + exprString(e.X)
	case *ast.Binary:
		return exprString(e.X) + " " + e.Op + " " + exprString(e.Y)
	case *ast.Try:
		return exprString(e.X) + "?"
	case *ast.Tuple:
		return "(" + list(e.Elems) + ")"
	case *ast.TypeExprE:
		return typeString(e.Type)
	case *ast.CompositeLit:
		if e.Type == nil {
			return "{..}"
		}
		return typeString(e.Type) + "{..}"
	case *ast.FuncLit:
		return "this func"
	case *ast.Match:
		return "this match"
	case *ast.Go:
		return "go " + exprString(e.Call)
	}
	return "this expression"
}

// shortExprString is shorten(exprString(e)), built without stringifying
// past the kept prefix: it stops once more than 51 bytes would be emitted.
func shortExprString(e ast.Expr) string {
	w := &cappedExprWriter{}
	w.writeExpr(e)
	if w.n > 50 {
		return string(w.buf[:47]) + "..."
	}
	return string(w.buf)
}

type cappedExprWriter struct {
	buf []byte
	n   int
}

func (w *cappedExprWriter) writeString(s string) {
	if w.n > 50 {
		return
	}
	w.n += len(s)
	if w.n > 50 {
		keep := 51 - len(w.buf)
		if keep > len(s) {
			keep = len(s)
		}
		w.buf = append(w.buf, s[:keep]...)
		return
	}
	w.buf = append(w.buf, s...)
}

func (w *cappedExprWriter) writeList(es []ast.Expr) {
	for i, e := range es {
		if w.n > 50 {
			return
		}
		if i > 0 {
			w.writeString(", ")
		}
		w.writeExpr(e)
	}
}

func (w *cappedExprWriter) writeExpr(e ast.Expr) {
	if w.n > 50 {
		return
	}
	switch e := e.(type) {
	case nil:
	case *ast.Ident:
		w.writeString(cmp.Or(e.Source, e.Name))
	case *ast.BasicLit:
		if e.Kind == ast.StringLit && len(e.Text) == 0 {
			w.writeString("\"")
			w.writeString(e.Str)
			w.writeString("\"")
		} else {
			w.writeString(e.Text)
		}
	case *ast.Selector:
		w.writeExpr(e.X)
		w.writeString(".")
		w.writeString(e.Name)
	case *ast.Index:
		w.writeExpr(e.X)
		w.writeString("[")
		w.writeList(e.Args)
		w.writeString("]")
	case *ast.Slice:
		w.writeExpr(e.X)
		w.writeString("[")
		w.writeExpr(e.Lo)
		w.writeString(":")
		w.writeExpr(e.Hi)
		w.writeString("]")
	case *ast.Call:
		w.writeExpr(e.Fun)
		w.writeString("(")
		w.writeList(e.Args)
		w.writeString(")")
	case *ast.Unary:
		w.writeString(e.Op)
		w.writeExpr(e.X)
	case *ast.Binary:
		w.writeExpr(e.X)
		w.writeString(" ")
		w.writeString(e.Op)
		w.writeString(" ")
		w.writeExpr(e.Y)
	case *ast.Try:
		w.writeExpr(e.X)
		w.writeString("?")
	case *ast.Tuple:
		w.writeString("(")
		w.writeList(e.Elems)
		w.writeString(")")
	case *ast.TypeExprE:
		w.writeString(typeString(e.Type))
	case *ast.CompositeLit:
		if e.Type == nil {
			w.writeString("{..}")
		} else {
			w.writeString(typeString(e.Type))
			w.writeString("{..}")
		}
	case *ast.FuncLit:
		w.writeString("this func")
	case *ast.Match:
		w.writeString("this match")
	case *ast.Go:
		w.writeString("go ")
		w.writeExpr(e.Call)
	default:
		w.writeString("this expression")
	}
}
