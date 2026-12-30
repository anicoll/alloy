package check

import (
	"go/constant"

	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/hir"
	"github.com/anicoll/alloy/types"
)

// bcall is a call of a built-in function.
type bcall struct {
	name   string
	targs  []*types.Type
	args   []arg
	want   *types.Type
	pos    ast.Pos
	spread bool
}

type builtinFn func(f *fn, b *bcall) *opd

var builtins map[string]builtinFn // for every file
var rawBuiltins map[string]builtinFn

func init() {
	builtins = map[string]builtinFn{"len": biLen, "cap": biCap, "make": biMake, "append": biAppend, "min": biMinMax, "max": biMinMax,
		"panic": biPanic, "move": biMove, "box": biBox, "replace": biReplace, "swap": biSwap, "close": biMethod1("close"),
		"delete": biDelete, "clear": biClear, "copy": biCopy, "new": biNew, "recover": biNew, "complex": biNew, "real": biNew, "imag": biNew, "print": biNew, "println": biNew,
		"fields": biFieldsHead, "variants": biVariantsRemoved,
		"errorf": func(f *fn, b *bcall) *opd { return f.fmtCall("Errorf", b.args, b.pos) }}
	// SPEC 9, only in std.
	p, v, n := "p", "v", "n" // argument kinds: rawptr, a value of the pointer's type, int
	rawBuiltins = map[string]builtinFn{
		"ptr_load":        raw(hir.PtrLoad, "e", p),
		"ptr_store":       raw(hir.PtrStore, "", p, v),
		"ptr_add":         raw(hir.PtrAdd, "p", p, n),
		"ptr_sub":         raw(hir.PtrSub, "n", p, p),
		"ptr_ref":         biPtrRef(false),
		"ptr_mut":         biPtrRef(true),
		"ptr_cast":        biPtrCast,
		"ptr_of":          biPtrOf,
		"ptr_null":        biPtrNull,
		"ptr_is_null":     biPtrIsNull,
		"size_of":         raw(hir.SizeOf, "n"),
		"align_of":        raw(hir.AlignOf, "n"),
		"needs_drop":      biNeedsDrop,
		"type_is":         biTypeIs,
		"drop_at":         raw(hir.DropAt, "", p),
		"drop_fn":         raw(hir.DropFn, "b"),
		"forget":          biForget,
		"hash_of":         biHashOf,
		"mem_alloc":       raw(hir.MemAlloc, "t", n),
		"mem_free":        raw(hir.MemFree, "", p, n),
		"mem_realloc":     raw(hir.MemRealloc, "p", p, n, n),
		"mem_copy":        raw(hir.MemCopy, "", p, p, n),
		"mem_move":        raw(hir.MemMove, "", p, p, n),
		"mem_zero":        raw(hir.MemZero, "", p, n),
		"list_ptr":        raw(hir.ListPtr, "le", "l"),
		"list_cap":        raw(hir.ListCap, "n", "l"),
		"list_set":        raw(hir.ListSet, "", "L", p, n, n),
		"list_from_raw":   raw(hir.ListFromRaw, "l", p, n, n),
		"window_from_raw": raw(hir.WindowRaw, "w", p, n),
		"str_ptr":         raw(hir.StrPtr, "b", "s"),
		"str_cap":         raw(hir.StrCap, "n", "s"),
		"str_set":         raw(hir.StrSet, "", "S", p, n, n),
		"str_from_raw":    raw(hir.StrFromRaw, "s", p, n, n),
		"str_window":      raw(hir.StrWindow, "S", p, n),
		"unchecked_get":   biUncheckedGet,
		"likely":          raw(hir.Likely, "B", "B"),
		"unlikely":        raw(hir.Unlikely, "B", "B"),
		"sqrt":            raw(hir.Sqrt, "f", "f"), "floor": raw(hir.Floor, "f", "f"), "ceil": raw(hir.Ceil, "f", "f"),
		"trunc": raw(hir.Trunc, "f", "f"), "fabs": raw(hir.Fabs, "f", "f"), "fma": raw(hir.Fma, "f", "f", "f", "f"),
		"popcount": raw(hir.Popcount, "n", "i"), "clz": raw(hir.Clz, "n", "i"), "ctz": raw(hir.Ctz, "n", "i"),
		"bswap": raw(hir.Bswap, "i", "i"), "rotl": raw(hir.RotL, "i", "i", n), "mul_hi": raw(hir.MulHi, "u", "u", "u"),
		"atomic_load": raw(hir.AtomicLoad, "n", p), "atomic_store": raw(hir.AtomicStore, "", p, n),
		"atomic_add": raw(hir.AtomicAdd, "n", p, n), "atomic_cas": raw(hir.AtomicCAS, "B", p, n, n),
		"scope_current": raw(hir.ScopeCurrent, "b"),
		"fn_ptr":        raw(hir.FnPtr, "b", "F"),
		"__json_enc":    biJSONEnc,
		"__json_dec":    biJSONDec,
	}
}

func (f *fn) builtinFor(name string) builtinFn {
	// A type called fields or variants converts, as if there were no builtin.
	if (name == "fields" || name == "variants") && f.c.isTypeName(&f.tscope, name) {
		return nil
	}
	if b := builtins[name]; b != nil {
		return b
	}
	b := rawBuiltins[name]
	if b != nil && !f.pkgStd() {
		if name == "sqrt" || name == "floor" || name == "ceil" || name == "trunc" {
			return nil
		}
		return func(f *fn, b *bcall) *opd {
			return f.bad(b.pos, "%s can only be used in the standard library (std)", b.name)
		}
	}
	return b
}

func (f *fn) count(b *bcall, n int) bool {
	if len(b.args) == n {
		return true
	}
	f.errf(b.pos, "%s takes %s, got %d", b.name, plural(n, "argument"), len(b.args))
	return false
}

func intr(t *types.Type, pos ast.Pos, op hir.Op, args ...hir.Expr) *hir.Intrinsic {
	return &hir.Intrinsic{T: ht(t, pos), Op: op, Args: args}
}

// raw makes a built-in out of an Op and a list of parameter kinds.
func raw(op hir.Op, res string, params ...string) builtinFn {
	return func(f *fn, b *bcall) *opd {
		c := f.c
		if !f.count(b, len(params)) {
			return c.badOpd(b.pos)
		}
		var elem, first *types.Type
		if len(b.targs) > 0 {
			elem = b.targs[0]
		}
		x := &hir.Intrinsic{Op: op, TArgs: b.targs}
		for i, k := range params {
			a := &b.args[i]
			what := "argument " + itoa(i+1) + " of " + b.name
			var v hir.Expr
			switch k {
			case "p":
				o := f.noRef(f.argOpd(a, nil))
				if o.isBad(c) {
					return o
				}
				if o.t.Kind != types.RawPtr {
					return f.bad(a.pos(), "%s must be a rawptr, not %s", what, f.describe(o))
				}
				if elem == nil {
					elem = o.t.Elem
				}
				v = f.take(o, what)
			case "v":
				v = f.use(f.argOpd(a, elem), elem, what)
			case "n":
				v = f.use(f.argOpd(a, c.tInt), c.tInt, what)
			case "u":
				v = f.use(f.argOpd(a, c.tUint), c.tUint, what)
			case "f":
				v = f.use(f.argOpd(a, c.tF64), c.tF64, what)
			case "B":
				v = f.use(f.argOpd(a, c.tBool), c.tBool, what)
			case "i":
				o := f.noRef(f.argOpd(a, first))
				if o.isBad(c) || o.t == nil || !o.t.IsInt() {
					return f.bad(a.pos(), "%s must be an integer", what)
				}
				v = f.take(o, what)
			case "l", "L", "s", "S":
				o := f.noRef(f.argOpd(a, nil))
				if o.isBad(c) {
					return o
				}
				kind := types.List
				if k == "s" || k == "S" {
					kind = types.String
				}
				if o.t == nil {
					x := f.toValue(o)
					o = val(x, x.Type(), o.pos)
				}
				if o.t.Kind != kind {
					return f.bad(a.pos(), "%s can't be %s", what, f.describe(o))
				}
				if kind == types.List && elem == nil {
					elem = o.t.Elem
				}
				o.tempOK = true
				v = f.borrow(o, k == "L" || k == "S")
			case "F":
				o := f.argOpd(a, nil)
				if _, ok := o.x.(*hir.FuncRef); !ok {
					return f.bad(a.pos(), "%s must be the name of a function", what)
				}
				v = o.x
			}
			if v.Type() == c.bad {
				return c.badOpd(b.pos)
			}
			if first == nil {
				first = v.Type()
			}
			x.Args = append(x.Args, v)
		}
		var t *types.Type
		switch res {
		case "":
			t = c.tVoid
		case "e":
			t = elem
		case "p", "i":
			t = first
		case "t", "le":
			if elem == nil {
				return f.bad(b.pos, "%s needs a type argument", b.name)
			}
			t = c.U.RawPtr(elem)
		case "l":
			t = c.U.List(elem)
		case "w":
			t = c.U.Ref(c.U.List(elem))
		case "b":
			t = c.U.RawPtr(c.tByte)
		case "n":
			t = c.tInt
		case "u":
			t = c.tUint
		case "f":
			t = c.tF64
		case "B":
			t = c.tBool
		case "s":
			t = c.tString
		case "S":
			t = c.U.Ref(c.tString)
		}
		if (op == hir.SizeOf || op == hir.AlignOf || op == hir.DropFn) && len(b.targs) != 1 {
			return f.bad(b.pos, "%s needs a type argument", b.name)
		}
		x.T = ht(t, b.pos)
		return val(x, t, b.pos)
	}
}

func biPtrRef(mut bool) builtinFn {
	return func(f *fn, b *bcall) *opd {
		if !f.count(b, 1) {
			return f.c.badOpd(b.pos)
		}
		o := f.noRef(f.argOpd(&b.args[0], nil))
		if o.isBad(f.c) || o.t.Kind != types.RawPtr {
			return f.bad(b.pos, "%s needs a rawptr", b.name)
		}
		r := &opd{x: &hir.Deref{T: ht(o.t.Elem, b.pos), X: f.take(o, "")}, t: o.t.Elem, pos: b.pos, place: true, fparam: -1}
		if !mut {
			r.ro = "ptr_ref is read-only"
		}
		return r
	}
}

func biPtrCast(f *fn, b *bcall) *opd {
	if len(b.targs) != 1 || !f.count(b, 1) {
		return f.bad(b.pos, "ptr_cast needs a type argument and a rawptr")
	}
	o := f.noRef(f.argOpd(&b.args[0], nil))
	if o.isBad(f.c) || o.t.Kind != types.RawPtr {
		return f.bad(b.pos, "ptr_cast needs a rawptr")
	}
	t := f.c.U.RawPtr(b.targs[0])
	return val(&hir.Conv{T: ht(t, b.pos), X: f.take(o, "")}, t, b.pos)
}

func biPtrOf(f *fn, b *bcall) *opd {
	if !f.count(b, 1) {
		return f.c.badOpd(b.pos)
	}
	o := f.noRef(f.argOpd(&b.args[0], nil))
	if o.isBad(f.c) {
		return o
	}
	if !o.place {
		return f.bad(b.pos, "ptr_of needs a variable")
	}
	t := f.c.U.RawPtr(o.t)
	return val(intr(t, b.pos, hir.PtrOfPlace, f.borrow(o, o.ro == "")), t, b.pos)
}

func biPtrNull(f *fn, b *bcall) *opd {
	if len(b.targs) != 1 || !f.count(b, 0) {
		return f.bad(b.pos, "ptr_null needs a type argument")
	}
	t := f.c.U.RawPtr(b.targs[0])
	return val(&hir.Repeat{T: ht(t, b.pos)}, t, b.pos)
}

func biPtrIsNull(f *fn, b *bcall) *opd {
	if !f.count(b, 1) {
		return f.c.badOpd(b.pos)
	}
	o := f.noRef(f.argOpd(&b.args[0], nil))
	if o.isBad(f.c) || o.t.Kind != types.RawPtr {
		return f.bad(b.pos, "ptr_is_null needs a rawptr")
	}
	return val(&hir.Binary{T: ht(f.c.tBool, b.pos), Op: "==", X: f.take(o, ""), Y: &hir.Repeat{T: ht(o.t, b.pos)}}, f.c.tBool, b.pos)
}

func biNeedsDrop(f *fn, b *bcall) *opd {
	if len(b.targs) != 1 {
		return f.bad(b.pos, "needs_drop needs a type argument")
	}
	return konst(constant.MakeBool(b.targs[0].NeedsDrop()), utBool, nil, b.pos)
}

func biTypeIs(f *fn, b *bcall) *opd {
	if len(b.targs) != 2 {
		return f.bad(b.pos, "type_is needs two type arguments")
	}
	return konst(constant.MakeBool(b.targs[0] == b.targs[1]), utBool, nil, b.pos)
}

func biForget(f *fn, b *bcall) *opd {
	if !f.count(b, 1) {
		return f.c.badOpd(b.pos)
	}
	return val(intr(f.c.tVoid, b.pos, hir.Forget, f.take(f.argOpd(&b.args[0], nil), "forget")), f.c.tVoid, b.pos)
}

func biHashOf(f *fn, b *bcall) *opd {
	if !f.count(b, 1) {
		return f.c.badOpd(b.pos)
	}
	o := f.argOpd(&b.args[0], nil)
	if o.isBad(f.c) {
		return o
	}
	return f.hashOf(f.noRef(o), b.pos)
}

func biUncheckedGet(f *fn, b *bcall) *opd {
	if !f.count(b, 2) {
		return f.c.badOpd(b.pos)
	}
	o := f.argOpd(&b.args[0], nil)
	if o.isBad(f.c) {
		return o
	}
	if o = f.container(o); o == nil || o.t.Kind == types.Struct {
		return f.bad(b.pos, "unchecked_get needs a list")
	}
	i := f.use(f.argOpd(&b.args[1], f.c.tInt), f.c.tInt, "the index")
	return f.elem(o, i, true, b.pos)
}

// ---- built-ins for everyone ----

func biLen(f *fn, b *bcall) *opd {
	c := f.c
	if !f.count(b, 1) {
		return c.badOpd(b.pos)
	}
	o := f.argOpd(&b.args[0], nil)
	if o.isBad(c) {
		return o
	}
	if o.cv != nil && o.cv.Kind() == constant.String {
		return f.intOpd(int64(len(constant.StringVal(o.cv))), b.pos)
	}
	if o.t != nil {
		if q := f.container(o); q != nil && q.t.Kind != types.Struct {
			if q.t.Kind == types.Array {
				return f.intOpd(q.t.Len, b.pos)
			}
			return val(intr(c.tInt, b.pos, hir.Len, f.borrow(q, false)), c.tInt, b.pos)
		}
		if h, _, _ := f.findMethod(o, "len"); h != nil {
			return f.callMethod(o, "len", nil, nil, b.pos)
		}
	}
	return f.bad(b.pos, "len doesn't work on %s", f.describe(o))
}

func biCap(f *fn, b *bcall) *opd {
	c := f.c
	if !f.count(b, 1) {
		return c.badOpd(b.pos)
	}
	o := f.argOpd(&b.args[0], nil)
	if o.isBad(c) {
		return o
	}
	if o.t != nil {
		if q := f.container(o); q != nil {
			switch q.t.Kind {
			case types.List:
				// A window, a borrowed list and a list in the frame say 0 for
				// "not my storage". Their cap is their length, as in Go.
				return f.blockExpr(b.pos, func() *opd {
					xs := f.source(q)
					room := val(intr(c.tInt, b.pos, hir.ListCap, f.borrow(xs, false)), c.tInt, b.pos)
					return f.preludeCall(b.pos, "__at_least", room, f.lenOf(xs, b.pos))
				})
			case types.Array:
				return f.intOpd(q.t.Len, b.pos)
			}
		}
	}
	return f.bad(b.pos, "cap doesn't work on %s", f.describe(o))
}

func biMake(f *fn, b *bcall) *opd {
	c := f.c
	if len(b.args) == 0 {
		return f.bad(b.pos, "make needs a type: make([]int, n)")
	}
	te := f.typeExpr(b.args[0].e)
	if te == nil {
		return f.bad(b.pos, "the first argument of make must be a type")
	}
	t := c.resolve(&f.tscope, te)
	if t == c.bad {
		return c.badOpd(b.pos)
	}
	size := func(i int) *opd {
		x, o := f.indexValue(b.args[i].e, -1)
		if o.isBad(c) {
			return o
		}
		return val(x, c.tInt, o.pos)
	}
	switch {
	case c.isPrelude(t, "Map"):
		if fo, ok := c.prelude.objs["__map_sized"].(*funcObj); ok && len(b.args) == 2 {
			return f.callFunc(fo, nil, nil, []arg{{o: size(1)}}, t.Named.Args, nil, b.pos)
		}
		if !f.count(b, 1) {
			return c.badOpd(b.pos)
		}
		return f.zero(t, b.pos, "")
	case c.isPrelude(t, "Chan"):
		n := f.intOpd(0, b.pos)
		if len(b.args) > 1 {
			n = size(1)
		}
		fo, ok := c.prelude.objs["__chan_new"].(*funcObj)
		if !ok {
			return f.bad(b.pos, "the prelude has no function __chan_new")
		}
		return f.callFunc(fo, nil, nil, []arg{{o: n}}, t.Named.Args, nil, b.pos)
	case t.Kind == types.List:
	default:
		return f.bad(b.pos, "make works on lists, maps and channels, not %s", c.ts(t))
	}
	if len(b.args) < 2 || len(b.args) > 3 {
		return f.bad(b.pos, "make([]T, n) needs a length").help(f, "an empty list is []T{}; make([]T, 0, n) has room for n")
	}
	n := size(1)
	if n.isBad(c) {
		return n
	}
	pt := c.U.RawPtr(t.Elem)
	isZero := func(o *opd) bool { k, ok := o.x.(*hir.Const); return ok && k.V == int64(0) }
	return f.blockExpr(b.pos, func() *opd {
		ln := n
		if !pure(n.x) || len(b.args) == 3 {
			ln = f.hidden("n", n)
		} else if _, isConst := n.x.(*hir.Const); !isConst {
			ln = f.hidden("n", n)
		}
		cp := ln
		if len(b.args) == 3 {
			cp = f.hidden("cap", size(2))
			f.panicIf(&hir.Binary{T: ht(c.tBool, b.pos), Op: ">", X: f.take(ln, ""), Y: f.take(cp, "")}, "make: length is larger than capacity", b.pos)
		}
		// A Const needn't be a constant of the language, which would be in
		// range: strings.Index folds to one that can be -1.
		inRange := func(o *opd) bool {
			k, ok := o.x.(*hir.Const)
			if !ok {
				return false
			}
			v, ok := k.V.(int64)
			return ok && v >= 0 && v <= maxListLen
		}
		if !inRange(ln) {
			f.panicIf(&hir.Binary{T: ht(c.tBool, b.pos), Op: "<", X: f.take(ln, ""), Y: f.intConst(0, b.pos)}, "make: negative length", b.pos)
		}
		if !inRange(cp) {
			f.panicIf(&hir.Binary{T: ht(c.tBool, b.pos), Op: ">", X: f.take(cp, ""), Y: f.intConst(maxListLen, b.pos)}, "make: length out of range", b.pos)
		}
		// With no capacity argument the allocation is the length, so a
		// zeroed allocation replaces alloc + MemZero: large blocks then
		// come from calloc, whose fresh pages need no eager zeroing.
		allocOp := hir.MemAlloc
		if len(b.args) == 2 && c.zeroBytes(t.Elem) {
			allocOp = hir.MemAllocZero
		}
		p := f.hidden("p", val(&hir.Intrinsic{T: ht(pt, b.pos), Op: allocOp, TArgs: []*types.Type{t.Elem}, Args: []hir.Expr{f.take(cp, "")}}, pt, b.pos))
		if !isZero(n) {
			if c.zeroBytes(t.Elem) {
				if allocOp == hir.MemAlloc {
					f.emit(&hir.ExprStmt{Pos: b.pos, X: intr(c.tVoid, b.pos, hir.MemZero, f.take(p, ""), f.take(ln, ""))})
				}
			} else {
				z := f.zero(t.Elem, b.pos, "every element")
				if z.isBad(c) {
					return z
				}
				f.count_(ln, b.pos, func(i *opd) {
					at := intr(pt, b.pos, hir.PtrAdd, f.take(p, ""), f.take(i, ""))
					f.emit(&hir.ExprStmt{Pos: b.pos, X: intr(c.tVoid, b.pos, hir.PtrStore, at, f.toValue(z))})
				})
			}
		}
		return val(intr(t, b.pos, hir.ListFromRaw, f.take(p, ""), f.take(ln, ""), f.take(cp, "")), t, b.pos)
	})
}

// maxListLen is the most elements a list can have. The optimiser counts on
// lengths being far below the largest int (opt/prove.go), and running out of
// memory doesn't ensure that: elements may take no space, and LLVM removes an
// allocation nobody uses. __max_len in std/prelude/list.alloy is the same.
const maxListLen = 1 << 47

// count_ emits a loop from 0 to n.
func (f *fn) count_(n *opd, pos ast.Pos, body func(i *opd)) {
	c := f.c
	i := f.hidden("i", f.intOpd(0, pos))
	b := f.block(func() { body(i) })
	f.emit(&hir.Loop{Label: &hir.Label{Name: "loop"},
		Cond: &hir.Binary{T: ht(c.tBool, pos), Op: "<", X: f.take(i, ""), Y: f.take(n, "")},
		Body: b, Post: &hir.Block{Stmts: []hir.Stmt{f.incr(i, 1)}}})
}

func (f *fn) incr(i *opd, by int64) hir.Stmt {
	return &hir.Assign{Place: i.x, Pos: i.pos, Value: &hir.Binary{T: ht(i.t, i.pos), Op: "+", X: f.take(i, ""), Y: f.intConst(by, i.pos)}}
}

func (f *fn) panicIf(cond hir.Expr, msg string, pos ast.Pos) {
	c := f.c
	f.emit(&hir.IfStmt{Cond: intr(c.tBool, pos, hir.Unlikely, cond), Then: &hir.Block{Stmts: []hir.Stmt{
		&hir.ExprStmt{Pos: pos, X: intr(c.tNever, pos, hir.Panic, &hir.Const{T: ht(c.U.Ref(c.tString), pos), V: msg})}}}})
}

func biAppend(f *fn, b *bcall) *opd {
	c := f.c
	if len(b.args) == 0 {
		return f.bad(b.pos, "append needs a list")
	}
	o := f.argOpd(&b.args[0], b.want)
	if o.isBad(c) {
		return o
	}
	if o.t == nil || f.noRef(o).t.Kind != types.List {
		return f.bad(b.pos, "append needs a list, not %s", f.describe(o))
	}
	if o.place && (o.t.Kind == types.Ref || o.v == nil || !o.v.owned) {
		return f.bad(b.pos, "append takes over the list, but %s is borrowed here", o.text()).
			help(f, "write "+o.text()+".append(v) to add to it in place")
	}
	if !o.place && o.t.Kind == types.Ref {
		return f.bad(b.pos, "append takes over the list, but %s is only borrowed", o.text()).help(f, "clone it first: append("+o.text()+".clone(), ..)")
	}
	return f.blockExpr(b.pos, func() *opd {
		t := f.hidden("t", o)
		f.appendTo(t, b)
		return f.moveOf(t)
	})
}

func (f *fn) appendTo(t *opd, b *bcall) {
	for i := 1; i < len(b.args); i++ {
		m := "append"
		if b.spread && i == len(b.args)-1 {
			m = "extend"
		}
		f.emitCall(b.pos, f.callMethod(t, m, b.args[i:i+1], nil, b.pos))
	}
}

func biMinMax(f *fn, b *bcall) *opd {
	c := f.c
	if len(b.args) == 0 {
		return f.bad(b.pos, "%s needs an argument", b.name)
	}
	op := "<"
	if b.name == "max" {
		op = ">"
	}
	var t *types.Type
	allConst := true
	for i := range b.args {
		o := f.argOpd(&b.args[i], nil)
		if o.isBad(c) {
			return o
		}
		if o.t != nil {
			o = f.noRef(o)
			b.args[i].o = o
			if t == nil {
				t = o.t
			}
		}
		allConst = allConst && o.cv != nil
	}
	for i := range b.args {
		o := b.args[i].o
		if t != nil && o.t == nil && f.representable(o, t) {
			o = f.typed(o, t)
			b.args[i].o = o
		}
		if t != o.t && !allConst || o.t != nil && !o.t.IsNumber() || o.cv != nil && (o.cv.Kind() == constant.String || o.cv.Kind() == constant.Bool) {
			if o.isBad(c) {
				return o
			}
			if t != nil && t.IsNumber() || o.t != nil && o.t.IsNumber() {
				return f.bad(o.pos, "mismatched types in %s: %s and %s", b.name, f.describe(b.args[0].o), f.describe(o))
			}
			return f.bad(o.pos, "%s works on numbers, not %s", b.name, f.describe(o))
		}
	}
	if allConst {
		best := b.args[0].o
		for _, a := range b.args[1:] {
			r := f.foldBinary(&ast.Binary{Pos: b.pos, Op: op, X: &ast.Ident{Name: "a"}, Y: &ast.Ident{Name: "b"}}, a.o, best)
			if r.isBad(c) {
				return r
			}
			if constant.BoolVal(r.cv) {
				best = a.o
			}
		}
		r := *best
		r.pos, r.name = b.pos, ""
		return &r
	}
	return f.blockExpr(b.pos, func() *opd {
		best := f.hidden("a", b.args[0].o)
		for _, a := range b.args[1:] {
			y := a.o
			if y.cv == nil {
				y = f.hidden("b", y)
			}
			if t.IsFloat() {
				// Go's rules for NaN and the sign of zero need more than one compare.
				best = f.preludeCall(b.pos, "__f"+b.name, best, y)
			} else {
				pick := &hir.If{T: ht(t, b.pos), Cond: &hir.Binary{T: ht(c.tBool, b.pos), Op: op, X: f.toValue(best), Y: f.toValue(y)},
					Then: f.toValue(best), Else: f.toValue(y)}
				best = val(pick, t, b.pos)
			}
			if len(b.args) > 2 {
				best = f.hidden("a", best)
			}
		}
		return val(f.toValue(best), t, b.pos)
	})
}

func biPanic(f *fn, b *bcall) *opd {
	c := f.c
	if !f.count(b, 1) {
		return c.badOpd(b.pos)
	}
	o := f.argOpd(&b.args[0], nil)
	if o.isBad(c) {
		return o
	}
	if t := f.noRef0(f.typeOf(o)); t.Kind != types.String {
		o = f.format(plainSpec(), o, b.pos)
		if o.isBad(c) {
			return o
		}
	}
	return val(intr(c.tNever, b.pos, hir.Panic, f.use(o, c.U.Ref(c.tString), "the message of panic")), c.tNever, b.pos)
}

func (f *fn) noRef0(t *types.Type) *types.Type {
	for t.Kind == types.Ref {
		t = t.Elem
	}
	return t
}

func biMove(f *fn, b *bcall) *opd {
	c := f.c
	if !f.count(b, 1) {
		return c.badOpd(b.pos)
	}
	o := f.argOpd(&b.args[0], b.want)
	if o.isBad(c) {
		return o
	}
	if o.t != nil && o.t.Kind == types.Ref && o.place {
		f.cantMove(f.deref(o), "move")
		return c.badOpd(b.pos)
	}
	if x := f.moveField(b.args[0].e, o); x != nil {
		return x
	}
	r := val(nil, f.typeOf(o), b.pos)
	if r.x = f.take(o, "move"); o.cv != nil {
		return o
	}
	if r.x.Type() == c.bad {
		return c.badOpd(b.pos)
	}
	r.clo, r.borrows = o.clo, o.borrows
	return r
}

func biBox(f *fn, b *bcall) *opd {
	c := f.c
	if !f.count(b, 1) {
		return c.badOpd(b.pos)
	}
	want := b.want
	if want != nil && want.Kind == types.Ref {
		want = want.Elem
	}
	var elem *types.Type
	if want != nil && want.Kind == types.Box {
		elem = want.Elem
	}
	o := f.argOpd(&b.args[0], elem)
	if o.isBad(c) {
		return o
	}
	if elem == nil {
		elem = f.noRef0(f.typeOf(o))
	}
	x := f.use(o, elem, "box")
	t := c.U.Box(elem)
	return val(&hir.BoxNew{T: ht(t, b.pos), X: x}, t, b.pos)
}

func (f *fn) mutPlace(a *arg, what string) *opd {
	o := f.argOpd(a, nil)
	if o.isBad(f.c) {
		return o
	}
	if o.t != nil {
		o = f.noRef(o)
	}
	if !o.place {
		return f.bad(a.pos(), "%s must be a variable or a part of one", what)
	}
	if !f.canMutate(o, "change") {
		return f.c.badOpd(a.pos())
	}
	return o
}

// replace(place, v) stores v and returns what was there.
func biReplace(f *fn, b *bcall) *opd {
	c := f.c
	if !f.count(b, 2) {
		return c.badOpd(b.pos)
	}
	o := f.mutPlace(&b.args[0], "the first argument of replace")
	if o.isBad(c) {
		return o
	}
	v := f.use(f.argOpd(&b.args[1], o.t), o.t, "the new value")
	if v.Type() == c.bad {
		return c.badOpd(b.pos)
	}
	return f.blockExpr(b.pos, func() *opd {
		f.repointPlace(o)
		nv := f.hidden("new", val(v, o.t, b.pos))
		pt := c.U.RawPtr(o.t)
		p := f.hidden("p", val(intr(pt, b.pos, hir.PtrOfPlace, f.borrow(o, true)), pt, b.pos))
		f.notWindow(o, p, b.pos)
		old := f.hidden("old", val(intr(o.t, b.pos, hir.PtrLoad, f.take(p, "")), o.t, b.pos))
		f.emit(&hir.ExprStmt{Pos: b.pos, X: intr(c.tVoid, b.pos, hir.PtrStore, f.take(p, ""), f.take(nv, ""))})
		return val(f.take(old, ""), o.t, b.pos)
	})
}

// swap(xs, i, j) or swap(a, b).
func biSwap(f *fn, b *bcall) *opd {
	c := f.c
	if len(b.args) == 2 {
		x, y := f.mutPlace(&b.args[0], "argument 1 of swap"), f.mutPlace(&b.args[1], "argument 2 of swap")
		if x.isBad(c) || y.isBad(c) {
			return c.badOpd(b.pos)
		}
		if x.t != y.t {
			return f.bad(b.pos, "mismatched types in swap: %s and %s", f.describe(x), f.describe(y))
		}
		return f.swapPlaces(x, y, b.pos)
	}
	if !f.count(b, 3) {
		return c.badOpd(b.pos)
	}
	o := f.argOpd(&b.args[0], nil)
	if o.isBad(c) {
		return o
	}
	q := f.container(o)
	if q == nil || q.t.Kind != types.List && q.t.Kind != types.Array {
		return f.bad(b.pos, "swap needs a list, not %s", f.describe(o))
	}
	if !q.place || !f.canMutate(q, "change") {
		return c.badOpd(b.pos)
	}
	i, io := f.indexValue(b.args[1].e, -1)
	j, jo := f.indexValue(b.args[2].e, -1)
	if io.isBad(c) || jo.isBad(c) {
		return c.badOpd(b.pos)
	}
	return f.blockExpr(b.pos, func() *opd {
		hi, hj := f.hidden("i", val(i, c.tInt, b.pos)), f.hidden("j", val(j, c.tInt, b.pos))
		f.emitCall(b.pos, f.swapPlaces(f.elem(q, f.take(hi, ""), false, b.pos), f.elem(q, f.take(hj, ""), false, b.pos), b.pos))
		return f.void(b.pos)
	})
}

// notWindow emits a check that the list o, which p points to, isn't a window
// xs[a:b]. Taking the list out of a mut parameter would make an owned list of
// elements that belong to xs. Fields and elements always own their list, and
// only lists of copy types have mutable windows.
func (f *fn) notWindow(o, p *opd, pos ast.Pos) {
	if o.t.Kind != types.List || !f.c.isCopy(o.t.Elem) {
		return
	}
	switch o.x.(type) {
	case *hir.Field, *hir.Index:
		return
	}
	f.emitCall(pos, f.preludeCall(pos, "__not_window", p))
}

// swapPlaces exchanges two places of the same type, which may be the same one.
func (f *fn) swapPlaces(x, y *opd, pos ast.Pos) *opd {
	c := f.c
	return f.blockExpr(pos, func() *opd {
		f.repointPlace(x)
		f.repointPlace(y)
		pt := c.U.RawPtr(x.t)
		load := func(n string, p *opd) *opd {
			return f.hidden(n, val(intr(x.t, pos, hir.PtrLoad, f.take(p, "")), x.t, pos))
		}
		// The borrow checker doesn't follow p and q: whatever the places run to
		// find themselves must be done before either pointer is taken. A place
		// found by a call is held by a borrow until then.
		x, y = f.hoistPlace(x, pos), f.hoistPlace(y, pos)
		if !direct(x.x) {
			b := f.borrow(x, true)
			x = f.deref(f.hidden("x", val(b, b.Type(), pos)))
		}
		var p, q *opd
		ptr := func(n string, o *opd) *opd {
			return f.hidden(n, val(intr(pt, pos, hir.PtrOfPlace, f.borrow(o, true)), pt, pos))
		}
		if direct(y.x) {
			p = ptr("p", x)
			q = ptr("q", y)
		} else {
			q = ptr("q", y)
			p = ptr("p", x)
		}
		f.notWindow(x, p, pos)
		f.notWindow(y, q, pos)
		a, b := load("a", p), load("b", q)
		f.emit(&hir.ExprStmt{Pos: pos, X: intr(c.tVoid, pos, hir.PtrStore, f.take(p, ""), f.take(b, ""))})
		f.emit(&hir.ExprStmt{Pos: pos, X: intr(c.tVoid, pos, hir.PtrStore, f.take(q, ""), f.take(a, ""))})
		return f.void(pos)
	})
}

// hoistPlace is o with its impure indices evaluated.
func (f *fn) hoistPlace(o *opd, pos ast.Pos) *opd {
	r := *o
	r.x = f.hoistIndex(o.x, pos)
	return &r
}

// direct reports whether finding a place runs no code but bounds checks.
func direct(x hir.Expr) bool {
	switch x := x.(type) {
	case *hir.Index:
		return direct(x.X) && pure(x.I)
	case *hir.Field:
		return direct(x.X)
	case *hir.Deref:
		return direct(x.X)
	}
	return pure(x)
}

func biMethod1(name string) builtinFn {
	return func(f *fn, b *bcall) *opd {
		if !f.count(b, 1) {
			return f.c.badOpd(b.pos)
		}
		return f.callMethod(f.argOpd(&b.args[0], nil), name, nil, nil, b.pos)
	}
}

func biDelete(f *fn, b *bcall) *opd {
	if !f.count(b, 2) {
		return f.c.badOpd(b.pos)
	}
	r := f.callMethod(f.argOpd(&b.args[0], nil), "remove", b.args[1:], nil, b.pos)
	if r.isBad(f.c) {
		return r
	}
	return f.blockExpr(b.pos, func() *opd {
		f.emitCall(b.pos, r)
		return f.void(b.pos)
	})
}

// clear(m) empties a map. For a list Go's clear sets every element to zero, but
// s.clear() removes them, so clear(s) would be easy to get wrong.
func biClear(f *fn, b *bcall) *opd {
	if !f.count(b, 1) {
		return f.c.badOpd(b.pos)
	}
	o := f.argOpd(&b.args[0], nil)
	if !o.isBad(f.c) && f.noRef0(f.typeOf(o)).Kind == types.List {
		return f.bad(b.pos, "clear only works on maps").help(f, "write xs.clear() to remove the elements, or a loop to set them")
	}
	return f.callMethod(o, "clear", nil, nil, b.pos)
}

// copy(dst, src) for lists of copy types.
func biCopy(f *fn, b *bcall) *opd {
	c := f.c
	if !f.count(b, 2) {
		return c.badOpd(b.pos)
	}
	d, s := f.argOpd(&b.args[0], nil), f.argOpd(&b.args[1], nil)
	if d.isBad(c) || s.isBad(c) {
		return c.badOpd(b.pos)
	}
	dt, st := f.noRef0(f.typeOf(d)), f.noRef0(f.typeOf(s))
	if dt.Kind != types.List || !c.isCopy(dt.Elem) || st != dt && !(st.Kind == types.String && dt.Elem == c.tByte) {
		return f.bad(b.pos, "copy works on two lists of the same copy type, not %s and %s", f.describe(d), f.describe(s)).
			help(f, "for other lists use xs.extend(ys)")
	}
	pt := c.U.RawPtr(dt.Elem)
	dx := f.use(d, c.U.RefMut(dt), "the first argument of copy")
	if dx.Type() == c.bad {
		return c.badOpd(b.pos)
	}
	return f.blockExpr(b.pos, func() *opd {
		src := f.hidden("src", val(f.use(s, c.U.Ref(st), ""), c.U.Ref(st), b.pos))
		dst := f.hidden("dst", val(dx, c.U.RefMut(dt), b.pos))
		length := func(o *opd) *opd {
			return val(intr(c.tInt, b.pos, hir.Len, f.borrow(f.deref(o), false)), c.tInt, b.pos)
		}
		n := f.hidden("n", biMinMax(f, &bcall{name: "min", args: []arg{{o: length(dst)}, {o: length(src)}}, pos: b.pos}))
		op := hir.ListPtr
		if st.Kind == types.String {
			op = hir.StrPtr
		}
		f.emit(&hir.ExprStmt{Pos: b.pos, X: intr(c.tVoid, b.pos, hir.MemMove, intr(pt, b.pos, hir.ListPtr, f.borrow(f.deref(dst), false)),
			intr(pt, b.pos, op, f.borrow(f.deref(src), false)), f.take(n, ""))})
		return val(f.take(n, ""), c.tInt, b.pos)
	})
}

func biNew(f *fn, b *bcall) *opd {
	r := f.bad(b.pos, "undefined: %s", b.name)
	switch b.name {
	case "new":
		return r.help(f, "write &T{..} or box(v)")
	case "recover":
		return r.help(f, "a panic ends the program; return a Result for errors that can be handled")
	case "complex", "real", "imag":
		return r.help(f, "there are no complex numbers")
	}
	return r.help(f, "use fmt.Println")
}

// moveField is move(x.f) of a local struct x without a drop method: it takes
// the field and gives up x, whose other fields are dropped. It returns nil if
// e is not that.
func (f *fn) moveField(e ast.Expr, o *opd) *opd {
	c := f.c
	sel, ok := e.(*ast.Selector)
	if !ok || !o.place || o.t == nil || c.isCopy(o.t) {
		return nil
	}
	fx, ok := o.x.(*hir.Field)
	if !ok {
		return nil
	}
	id, ok := sel.X.(*ast.Ident)
	if !ok {
		return nil
	}
	v := f.lookupVar(id.Name, id.Pos)
	if v != nil && v.fields != nil {
		v = v.fields.whole // move(f.value) is move of the receiver's field
	}
	if v == nil || !v.owned || v.byRef || v.t.Kind != types.Struct || v.t.Named.DropFn != "" {
		return nil
	}
	if x, ok := fx.X.(*hir.Var); !ok || x.Local != v.local {
		return nil
	}
	pat := &hir.TuplePat{}
	for range v.t.Named.Fields {
		pat.Args = append(pat.Args, &hir.WildPat{})
	}
	l := &hir.Local{Name: sel.Name, Type: o.t, Pos: o.pos}
	pat.Args[fx.Index] = &hir.BindPat{Local: l, Mode: hir.BindMove}
	whole := &hir.Move{T: ht(v.t, o.pos), Place: fx.X}
	body := &hir.Move{T: ht(o.t, o.pos), Place: &hir.Var{T: ht(o.t, o.pos), Local: l}}
	r := val(&hir.Match{T: ht(o.t, o.pos), X: whole, ByMove: true, Exhaustive: true, Arms: []*hir.Arm{{Pat: pat, Body: body}}}, o.t, o.pos)
	r.clo, r.borrows = o.clo, o.borrows
	return r
}
