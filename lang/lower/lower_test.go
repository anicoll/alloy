package lower_test

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anicoll/alloy/lang/diag"
	"github.com/anicoll/alloy/lang/hir"
	"github.com/anicoll/alloy/lang/lower"
	"github.com/anicoll/alloy/lang/mir"
	"github.com/anicoll/alloy/lang/types"
)

var update = flag.Bool("update", false, "rewrite the golden files")

// build holds the types and small constructors of a hand-written HIR program.
type build struct {
	u                             *types.Universe
	void, never, intT, boolT, str *types.Type
}

func newBuild() *build {
	u := types.NewUniverse()
	return &build{u: u, void: u.Basic(types.Void), never: u.Basic(types.Never),
		intT: u.Basic(types.Int64), boolT: u.Basic(types.Bool), str: u.Basic(types.String)}
}

func t(ty *types.Type) hir.T { return hir.T{Ty: ty} }

func local(name string, ty *types.Type) *hir.Local { return &hir.Local{Name: name, Type: ty} }

func v(l *hir.Local) *hir.Var { return &hir.Var{T: t(l.Type), Local: l} }

func get(p hir.Expr) *hir.Copy { return &hir.Copy{T: t(p.Type()), Place: p} }

func mv(l *hir.Local) *hir.Move { return &hir.Move{T: t(l.Type), Place: v(l)} }

func (b *build) n(x int64) *hir.Const { return &hir.Const{T: t(b.intT), V: x} }

func (b *build) s(x string) *hir.Const { return &hir.Const{T: t(b.str), V: x} }

func (b *build) ref(p hir.Expr) *hir.Borrow {
	return &hir.Borrow{T: t(b.u.Ref(p.Type())), Place: p}
}

func (b *build) mut(p hir.Expr) *hir.Borrow {
	return &hir.Borrow{T: t(b.u.RefMut(p.Type())), Place: p, Mut: true}
}

func (b *build) bin(op string, x, y hir.Expr) *hir.Binary {
	ty := x.Type()
	switch op {
	case "==", "!=", "<", "<=", ">", ">=":
		ty = b.boolT
	}
	return &hir.Binary{T: t(ty), Op: op, X: x, Y: y}
}

func call(f *hir.Func, args ...hir.Expr) *hir.Call {
	return &hir.Call{T: t(f.Result), Fn: f, Args: args}
}

func do(e hir.Expr) *hir.ExprStmt { return &hir.ExprStmt{X: e} }

func body(ss ...hir.Stmt) *hir.Block { return &hir.Block{Stmts: ss} }

func let(l *hir.Local, init hir.Expr) *hir.Let { return &hir.Let{Local: l, Init: init} }

func ret(e hir.Expr) *hir.Return { return &hir.Return{Value: e} }

func (b *build) fn(name string, res *types.Type, params []*hir.Local, ss ...hir.Stmt) *hir.Func {
	return &hir.Func{Sym: name, Params: params, Result: res, Body: body(ss...)}
}

func (b *build) extern(name string, res *types.Type, ts ...*types.Type) *hir.Func {
	f := &hir.Func{Sym: name, Extern: true, Result: res}
	for _, ty := range ts {
		f.Params = append(f.Params, local("", ty))
	}
	return f
}

// golden lowers the functions, verifies the MIR and compares its dump.
func golden(tt *testing.T, b *build, funcs ...*hir.Func) string {
	tt.Helper()
	p := &hir.Program{U: b.u, Funcs: funcs}
	d := &diag.List{}
	out := lower.LowerDiag(p, d)
	for _, x := range d.Diags {
		tt.Errorf("diagnostic: %s", x.Msg)
	}
	var sb strings.Builder
	mir.Dump(out, &sb)
	got := sb.String()
	if err := mir.Verify(out); err != nil {
		tt.Errorf("verify: %v\n%s", err, got)
	}
	file := filepath.Join("testdata", tt.Name()+".mir")
	if *update {
		os.MkdirAll("testdata", 0o755)
		os.WriteFile(file, []byte(got), 0o644)
	}
	want, err := os.ReadFile(file)
	if err != nil {
		tt.Fatal(err)
	}
	if got != string(want) {
		tt.Errorf("dump differs from %s:\n%s", file, got)
	}
	return got
}

// count is how often sub occurs in the dump.
func count(tt *testing.T, dump, sub string, want int) {
	tt.Helper()
	if n := strings.Count(dump, sub); n != want {
		tt.Errorf("%q occurs %d times, want %d\n%s", sub, n, want, dump)
	}
}

func TestLoop(tt *testing.T) {
	b := newBuild()
	list := b.u.List(b.intT)
	xs := local("xs", b.u.Ref(list))
	sum, i := local("sum", b.intT), local("i", b.intT)
	elems := &hir.Deref{T: t(list), X: get(v(xs))}
	lenOf := &hir.Intrinsic{T: t(b.intT), Op: hir.Len, Args: []hir.Expr{b.ref(elems)}}
	at := &hir.Index{T: t(b.intT), X: elems, I: get(v(i))}
	f := b.fn("sum", b.intT, []*hir.Local{xs},
		let(sum, b.n(0)),
		let(i, b.n(0)),
		&hir.Loop{
			Cond: &hir.Logic{T: t(b.boolT), And: true, X: b.bin("<", get(v(i)), lenOf), Y: b.bin("!=", get(v(sum)), b.n(100))},
			Body: body(
				&hir.IfStmt{Cond: b.bin("==", b.bin("%", get(at), b.n(2)), b.n(1)), Then: body(&hir.Continue{})},
				&hir.Assign{Place: v(sum), Value: b.bin("+", get(v(sum)), b.bin("/", get(at), get(v(i))))},
			),
			Post: body(&hir.Assign{Place: v(i), Value: b.bin("+", get(v(i)), b.n(1))}),
		},
		ret(get(v(sum))),
	)
	out := golden(tt, b, f)
	count(tt, out, "!= 0", 1) // only the division by a variable
	count(tt, out, " // loop", 1)
}

func TestDrops(tt *testing.T) {
	b := newBuild()
	mk := b.extern("mk", b.str)
	use := b.extern("use", b.void, b.u.Ref(b.str))
	take := b.extern("take", b.void, b.str)
	c := local("c", b.boolT)
	a, s := local("a", b.str), local("s", b.str)
	f := b.fn("f", b.str, []*hir.Local{c},
		let(a, call(mk)),
		let(s, call(mk)),
		&hir.Defer{Call: call(use, b.ref(v(a)))},
		&hir.IfStmt{Cond: get(v(c)), Then: body(
			&hir.Defer{Call: call(take, call(mk))},
			ret(mv(s)),
		)},
		do(call(use, b.ref(&hir.Temp{T: t(b.str), X: call(mk)}))),
		&hir.Assign{Place: v(s), Value: call(mk)},
		do(call(take, mv(s))),
		ret(call(mk)),
	)
	out := golden(tt, b, f, mk, use, take)
	count(tt, out, "use(_", 4)     // the declaration, the body, once per exit
	count(tt, out, "forget _4", 2) // the untaken side of the flag, per exit
}

func TestMatch(tt *testing.T) {
	b := newBuild()
	shape, _ := b.u.NamedType(types.Enum, "Shape")
	box := b.u.Box(b.str)
	shape.Named.Variants = []types.Variant{
		{Name: "Pair", Types: []*types.Type{b.str, b.str}},
		{Name: "Boxed", Types: []*types.Type{box}},
		{Name: "Num", Types: []*types.Type{b.intT}},
	}
	mk := b.extern("mk", shape)
	eq := b.extern("eq", b.boolT, b.u.Ref(b.str), b.u.Ref(b.str))
	left, inner, n := local("left", b.str), local("inner", b.str), local("n", b.intT)
	variant := func(i int, args ...hir.Pat) *hir.VariantPat {
		return &hir.VariantPat{Type: shape, Variant: i, Args: args}
	}
	num := func(x int64) *hir.ConstPat { return &hir.ConstPat{Value: b.n(x)} }
	byMove := &hir.Match{T: t(b.str), ByMove: true, Exhaustive: true, X: call(mk), Arms: []*hir.Arm{
		{Pat: variant(0, &hir.BindPat{Local: left, Mode: hir.BindMove}, &hir.WildPat{}), Body: mv(left)},
		{Pat: variant(1, &hir.DerefPat{X: &hir.BindPat{Local: inner, Mode: hir.BindMove}}), Body: mv(inner)},
		{Pat: variant(2, &hir.OrPat{Alts: []hir.Pat{num(1), num(2)}}), Body: b.s("small")},
		{Pat: variant(2, &hir.BindPat{Local: n, Mode: hir.BindCopy}), Guard: b.bin(">", get(v(n)), b.n(10)), Body: b.s("big")},
		{Pat: &hir.WildPat{}, Body: b.s("other")},
	}}
	f := b.fn("f", b.str, nil, ret(byMove))
	name := local("name", b.u.Ref(b.str))
	str := func(x string) *hir.ConstPat { return &hir.ConstPat{Value: b.s(x), Eq: eq} }
	pair := b.u.Tuple(b.str, b.boolT)
	p := local("p", b.u.Ref(pair))
	yes := &hir.ConstPat{Value: &hir.Const{T: t(b.boolT), V: true}}
	g := b.fn("g", b.intT, []*hir.Local{name, p},
		ret(&hir.Match{T: t(b.intT), Exhaustive: true, X: &hir.Deref{T: t(pair), X: get(v(p))}, Arms: []*hir.Arm{
			{Pat: &hir.TuplePat{Args: []hir.Pat{str("a"), yes}}, Body: b.n(1)},
			{Pat: &hir.TuplePat{Args: []hir.Pat{str("a"), &hir.WildPat{}}}, Body: b.n(2)},
			{Pat: &hir.TuplePat{Args: []hir.Pat{str("b"), yes}}, Body: b.n(3)},
			{Pat: &hir.WildPat{}, Body: b.n(4)},
		}}),
	)
	out := golden(tt, b, f, g, mk, eq)
	count(tt, out, "discr(", 1)
	count(tt, out, "mem_free", 1)
	count(tt, out, `&"a")`, 1) // tested once per path
}

func TestClosures(tt *testing.T) {
	b := newBuild()
	ft := b.u.Func([]*types.Type{b.intT}, b.intT)
	capS, x := local("s", b.u.Ref(b.str)), local("x", b.intT)
	size := func(c *hir.Local) hir.Expr {
		return &hir.Intrinsic{T: t(b.intT), Op: hir.Len, Args: []hir.Expr{get(v(c))}}
	}
	borrowing := b.fn("f$1", b.intT, []*hir.Local{x}, ret(b.bin("+", get(v(x)), size(capS))))
	borrowing.Captures = []*hir.Local{capS}
	capO, y := local("s", b.str), local("y", b.intT)
	size2 := func(c *hir.Local) hir.Expr {
		return &hir.Intrinsic{T: t(b.intT), Op: hir.Len, Args: []hir.Expr{b.ref(v(c))}}
	}
	owning := b.fn("f$2", b.intT, []*hir.Local{y}, ret(b.bin("+", get(v(y)), size2(capO))))
	owning.Captures = []*hir.Local{capO}
	double := b.fn("double", b.intT, []*hir.Local{local("z", b.intT)}, ret(b.n(2)))
	s, g := local("s", b.str), local("g", b.u.Ref(ft))
	apply := b.fn("apply", b.intT, []*hir.Local{g},
		ret(&hir.Call{T: t(b.intT), Ptr: get(v(g)), Args: []hir.Expr{b.n(1)}}))
	lit := func(f *hir.Func, heap bool, caps ...hir.Expr) hir.Expr {
		return b.ref(&hir.Temp{T: t(ft), X: &hir.Closure{T: t(ft), Fn: f, Captured: caps, Heap: heap}})
	}
	f := b.fn("f", b.void, nil,
		let(s, b.s("hi")),
		do(call(apply, lit(borrowing, false, b.ref(v(s))))),
		do(call(apply, b.ref(&hir.Temp{T: t(ft), X: &hir.FuncRef{T: t(ft), Fn: double}}))),
		do(call(apply, lit(owning, true, mv(s)))),
	)
	out := golden(tt, b, f, apply, double)
	count(tt, out, "fn double$shim", 1)
	count(tt, out, "envdrop=envdrop$", 1)
}

func TestTasks(tt *testing.T) {
	b := newBuild()
	task, _ := b.u.NamedType(types.Struct, "Task[string]")
	task.Named.Fields = []types.Field{{Name: "h", Type: b.u.RawPtr(b.u.Basic(types.Uint8))}}
	list := b.u.List(b.intT)
	xs, name := local("xs", b.u.Ref(list)), local("name", b.str)
	worker := b.fn("worker", b.str, []*hir.Local{xs, name}, ret(mv(name)))
	mk := b.extern("mk", b.str)
	data, th := local("data", list), local("t", task)
	spawn := func() hir.Expr {
		return &hir.Go{T: t(task), Fn: worker, Args: []hir.Expr{b.ref(v(data)), call(mk)}}
	}
	f := b.fn("f", b.void, nil,
		let(data, &hir.ListLit{T: t(list), Elems: []hir.Expr{b.n(1), b.n(2)}}),
		let(th, spawn()),
		&hir.Scope{Body: body(
			do(spawn()),
			&hir.Return{Cancel: true},
		)},
	)
	f.HasGo = true
	out := golden(tt, b, f, mk)
	count(tt, out, "rt_scope_cancel(", 3) // two calls and the declaration
	count(tt, out, "hold ", 2)
	count(tt, out, "fn worker$task", 1)
}

func TestValues(tt *testing.T) {
	b := newBuild()
	pair := b.u.Tuple(b.str, b.intT)
	box := b.u.Box(b.intT)
	arr := b.u.Array(4, b.intT)
	list := b.u.List(b.intT)
	mk := b.extern("mk", pair)
	push := b.extern("push", b.void, b.u.RefMut(list), b.intT)
	fail := b.extern("fail", b.never)
	fail.Cold = true
	s, a, xs, p := local("s", b.str), local("a", arr), local("xs", list), local("p", box)
	w := local("w", b.u.Ref(list))
	c := local("c", b.boolT)
	length := &hir.Intrinsic{T: t(b.intT), Op: hir.Len, Args: []hir.Expr{b.ref(v(xs))}}
	f := b.fn("f", b.intT, []*hir.Local{c},
		&hir.LetTuple{Locals: []*hir.Local{s, nil}, Init: call(mk)},
		let(a, &hir.Repeat{T: t(arr), X: b.n(7)}),
		let(xs, &hir.ListLit{T: t(list)}),
		do(call(push, b.mut(v(xs)), length)),
		let(p, &hir.BoxNew{T: t(box), X: b.n(3)}),
		let(w, &hir.Window{T: t(w.Type), Place: v(a), Lo: b.n(1), Hi: b.n(3)}),
		&hir.IfStmt{Cond: get(v(c)), Then: body(do(call(fail)))},
		&hir.Assign{Place: &hir.Index{T: t(b.intT), X: v(xs), I: b.n(0)}, Value: &hir.If{T: t(b.intT), Cond: get(v(c)), Then: b.n(1), Else: b.n(2)}},
		ret(&hir.Move{T: t(b.intT), Place: &hir.Deref{T: t(b.intT), X: v(p)}}),
	)
	out := golden(tt, b, f, mk, push, fail)
	count(tt, out, "// likely else", 1)
	count(tt, out, "mem_free", 1)
}
