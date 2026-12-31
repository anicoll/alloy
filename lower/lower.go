// Package lower turns HIR into MIR. See docs/MIR-NOTES.md for the conventions
// its output follows.
package lower

import (
	"fmt"
	"reflect"

	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/diag"
	"github.com/anicoll/alloy/hir"
	"github.com/anicoll/alloy/mir"
	"github.com/anicoll/alloy/types"
)

// Lower produces the MIR of a checked program.
func Lower(p *hir.Program) *mir.Program { return LowerDiag(p, &diag.List{}) }

// LowerDiag is Lower, reporting the few constructs that are not supported. The
// MIR for such a construct panics when it is reached.
func LowerDiag(p *hir.Program, d *diag.List) *mir.Program {
	l := &lowerer{
		u: p.U, d: d,
		out:      &mir.Program{U: p.U, BySym: map[string]*mir.Func{}},
		funcs:    map[*hir.Func]*mir.Func{},
		closures: map[*hir.Func]bool{},
		shims:    map[*hir.Func]string{},
		made:     map[string]bool{},
	}
	l.findClosures(p)
	for _, f := range p.Funcs {
		// The checker may look at a func literal more than once, and only
		// one of the copies is made a closure of. The others have captures
		// and no environment to find them in.
		if len(f.Captures) == 0 || l.closures[f] {
			l.declare(f)
		}
	}
	if p.Main != nil {
		l.declare(p.Main)
	}
	for i := 0; i < len(l.queue); i++ { // the queue grows while bodies are lowered
		l.body(l.queue[i])
	}
	l.out.Tables = p.Tables
	for _, v := range p.VTables {
		m := &mir.VTable{Iface: v.Iface, Concrete: v.Concrete, ID: v.ID}
		for _, h := range v.Methods {
			m.Methods = append(m.Methods, l.declare(h).Sym)
		}
		l.out.VTables = append(l.out.VTables, m)
	}
	if p.Main != nil {
		l.entry(l.funcs[p.Main])
	}
	return l.out
}

type lowerer struct {
	u        *types.Universe
	d        *diag.List
	out      *mir.Program
	funcs    map[*hir.Func]*mir.Func
	queue    []*hir.Func
	closures map[*hir.Func]bool // functions that take an env parameter
	shims    map[*hir.Func]string
	made     map[string]bool // generated helpers, by symbol
}

func (l *lowerer) basic(k types.Kind) *types.Type { return l.u.Basic(k) }
func (l *lowerer) void() *types.Type              { return l.u.Basic(types.Void) }
func (l *lowerer) intT() *types.Type              { return l.u.Basic(types.Int64) }
func (l *lowerer) boolT() *types.Type             { return l.u.Basic(types.Bool) }

// bytePtr is rawptr[byte], the type of every untyped pointer.
func (l *lowerer) bytePtr() *types.Type { return l.u.RawPtr(l.u.Basic(types.Uint8)) }

func isVoid(t *types.Type) bool { return t.Kind == types.Void || t.Kind == types.Never }

func (l *lowerer) add(f *mir.Func) *mir.Func {
	l.out.Funcs = append(l.out.Funcs, f)
	l.out.BySym[f.Sym] = f
	return f
}

// newFunc makes an empty function with a result and parameters.
func (l *lowerer) newFunc(sym string, pos ast.Pos, res *types.Type, params ...*types.Type) *mir.Func {
	f := &mir.Func{Sym: sym, Pos: pos, NParams: len(params)}
	f.NewLocal("", res, pos)
	for _, t := range params {
		f.NewLocal("", t, pos)
	}
	return f
}

// declare makes the signature of hf and queues its body.
func (l *lowerer) declare(hf *hir.Func) *mir.Func {
	if f := l.funcs[hf]; f != nil {
		return f
	}
	if f := l.out.BySym[hf.Sym]; f != nil && hf.Extern { // several declarations of one C function
		l.funcs[hf] = f
		return f
	}
	params := make([]*types.Type, len(hf.Params))
	for i, p := range hf.Params {
		params[i] = p.Type
	}
	if l.closures[hf] {
		params = append(params, l.bytePtr())
	}
	f := l.newFunc(hf.Sym, hf.Pos, hf.Result, params...)
	for i, p := range hf.Params {
		f.Locals[i+1].Name, f.Locals[i+1].Pos = p.Name, p.Pos
	}
	f.Extern, f.Inline, f.Cold, f.IsClosure = hf.Extern, hf.Inline, hf.Cold, l.closures[hf]
	f.Lends, f.Clones = hf.Lends, hf.Clones
	if f.IsClosure {
		f.Locals[f.NParams].Name = "env"
	}
	l.funcs[hf] = l.add(f)
	if !hf.Extern {
		l.queue = append(l.queue, hf)
	}
	return f
}

// findClosures marks the functions used by a Closure expression: their
// signature has an env parameter.
func (l *lowerer) findClosures(p *hir.Program) {
	seen := map[*hir.Func]bool{}
	var visit func(*hir.Func)
	visit = func(f *hir.Func) {
		if f == nil || seen[f] || f.Body == nil {
			return
		}
		seen[f] = true
		walk(f.Body, func(n any) bool {
			switch n := n.(type) {
			case *hir.Closure:
				l.closures[n.Fn] = true
				visit(n.Fn)
			case *hir.Call:
				visit(n.Fn)
			case *hir.FuncRef:
				visit(n.Fn)
			case *hir.Go:
				visit(n.Fn)
			}
			return true
		})
	}
	for _, f := range p.Funcs {
		visit(f)
	}
	visit(p.Main)
}

var (
	funcType  = reflect.TypeOf((*hir.Func)(nil))
	localType = reflect.TypeOf((*hir.Local)(nil))
	typeType  = reflect.TypeOf((*types.Type)(nil))
	labelType = reflect.TypeOf((*hir.Label)(nil))
)

// walk calls f on every node below n, in source order, without entering other
// functions. Where f returns false, it doesn't go below that node.
func walk(n any, f func(any) bool) {
	var rec func(v reflect.Value)
	rec = func(v reflect.Value) {
		switch v.Kind() {
		case reflect.Interface:
			if !v.IsNil() {
				rec(v.Elem())
			}
		case reflect.Pointer:
			if v.IsNil() {
				return
			}
			switch v.Type() {
			case funcType, localType, typeType, labelType:
				return
			}
			if f(v.Interface()) {
				rec(v.Elem())
			}
		case reflect.Struct:
			for i := range v.NumField() {
				if v.Type().Field(i).IsExported() {
					rec(v.Field(i))
				}
			}
		case reflect.Slice:
			for i := range v.Len() {
				rec(v.Index(i))
			}
		}
	}
	rec(reflect.ValueOf(n))
}

// shim returns the closure-convention wrapper of a plain function.
func (l *lowerer) shim(hf *hir.Func) string {
	if s, ok := l.shims[hf]; ok {
		return s
	}
	target := l.declare(hf)
	params := make([]*types.Type, 0, target.NParams+1)
	for _, p := range target.Locals[1 : 1+target.NParams] {
		params = append(params, p.Type)
	}
	res := target.Locals[0].Type
	f := l.newFunc(target.Sym+"$shim", target.Pos, res, append(params, l.bytePtr())...)
	f.IsClosure, f.Inline = true, true
	l.add(f)
	b := f.NewBlock()
	args := make([]mir.Operand, len(params))
	for i, t := range params {
		args[i] = use(mir.LocalID(i+1), t)
	}
	call := &mir.Call{Sym: target.Sym, Args: args, Dst: mir.L(0), Pos: target.Pos}
	b.Stmts = append(b.Stmts, call)
	b.Term = &mir.Return{}
	if res.Kind == types.Never {
		b.Term = &mir.Unreachable{}
	}
	l.shims[hf] = f.Sym
	return f.Sym
}

// use reads a whole local: a copy if the type allows, otherwise a move.
func use(id mir.LocalID, t *types.Type) mir.Operand {
	return read(mir.L(id), t)
}

func read(p mir.Place, t *types.Type) mir.Operand {
	k := mir.OpMove
	if t.IsCopy() {
		k = mir.OpCopy
	}
	return mir.Operand{Kind: k, Place: p, Type: t}
}

func constant(t *types.Type, v any) mir.Operand {
	return mir.Operand{Kind: mir.OpConst, Type: t, Const: v}
}

func (l *lowerer) intConst(n int64) mir.Operand { return constant(l.intT(), n) }

// entry generates alloy_main, which the C runtime calls. The checker's main
// returns nothing, or the exit code.
func (l *lowerer) entry(main *mir.Func) {
	i32 := l.basic(types.Int32)
	f := l.newFunc("alloy_main", main.Pos, i32)
	l.add(f)
	l.out.Main = f
	c := &fn{lowerer: l, f: f, voidID: -1}
	c.b = f.NewBlock()
	res := main.Locals[0].Type
	switch res {
	case i32:
		c.emit(&mir.Call{Sym: main.Sym, Dst: mir.L(0), Pos: main.Pos})
	default:
		c.emit(&mir.Call{Sym: main.Sym, Dst: c.voidPlace(), Pos: main.Pos})
		c.assign(mir.L(0), &mir.Use{X: constant(i32, int64(0))})
	}
	if res.Kind == types.Never {
		c.term(&mir.Unreachable{})
	} else {
		c.term(&mir.Return{})
	}
	c.finish()
}

// rtCall calls a runtime function, declaring it if the program has not.
func (c *fn) rtCall(sym string, args []mir.Operand, res *types.Type) mir.Operand {
	g := c.out.BySym[sym]
	if g == nil {
		params := make([]*types.Type, len(args))
		for i, a := range args {
			params[i] = a.Type
		}
		g = c.newFunc(sym, ast.Pos{}, res, params...)
		g.Extern = true
		c.add(g)
	}
	if len(args) != g.NParams {
		panic(fmt.Sprintf("lower: %s declared with %d parameters, want %d", sym, g.NParams, len(args)))
	}
	for i := range args { // std may declare it with other pointer or integer types
		if want := g.Locals[i+1].Type; args[i].Type != want {
			t := c.temp(want)
			c.assign(mir.L(t), &mir.Cast{X: args[i], To: want})
			args[i] = use(t, want)
		}
	}
	got := g.Locals[0].Type
	if isVoid(got) {
		c.emit(&mir.Call{Sym: sym, Args: args, Dst: c.voidPlace()})
		return constant(c.void(), nil)
	}
	t := c.temp(got)
	c.emit(&mir.Call{Sym: sym, Args: args, Dst: mir.L(t)})
	if got != res && !isVoid(res) {
		u := c.temp(res)
		c.assign(mir.L(u), &mir.Cast{X: use(t, got), To: res})
		t = u
	}
	return use(t, c.f.Locals[t].Type)
}
