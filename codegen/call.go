package codegen

import (
	"fmt"
	"strings"

	"github.com/anicoll/alloy/mir"
	"github.com/anicoll/alloy/types"
)

func signature(f *mir.Func) (params []*types.Type, res *types.Type) {
	for _, l := range f.Locals[1 : 1+f.NParams] {
		params = append(params, l.Type)
	}
	return params, f.Locals[0].Type
}

// pairParts splits a shared &string / &[]T argument.
func (e *fn) pairParts(o mir.Operand) (p, n string) {
	switch {
	case o.Kind == mir.OpConst:
		if s, ok := o.Const.(string); ok {
			return e.g.str(s), fmt.Sprint(len(s))
		}
		return "null", "0"
	case isPair(o.Type):
		a := e.view(e.place(o.Place))
		return a.p, a.n
	}
	// &mut or an owned value standing for a borrow: read the header.
	var h string
	if o.Type.Kind == types.Ref {
		h = e.operand(o)
	} else {
		h = e.place(o.Place)
	}
	p = e.val("load ptr, ptr %s, align 8%s", h, e.g.mark(outside))
	return p, e.loadLen(h)
}

// frozen reports a place that nobody can write to while a call runs. A large
// value of a copy type is passed as a pointer to it, without a copy, because a
// callee never writes to such a parameter: it copies it on entry if it wants to
// (function). There are two kinds of frozen places:
//
//   - a part of a local or parameter that is nowhere borrowed mutably, so that no
//     pointer that could write to it exists;
//   - anything reached through a shared borrow the function got as a parameter,
//     whose loan lasts until it returns. Not through a raw pointer or &mut.
func (e *fn) frozen(p mir.Place) bool {
	if direct(p) {
		return !e.mutable[p.Local]
	}
	t := e.f.Locals[p.Local].Type
	if l := int(p.Local); l < 1 || l > e.f.NParams || t.Kind != types.Ref || e.written[p.Local] {
		return false
	}
	for _, j := range p.Proj {
		if j.Kind == mir.ProjDeref && (t.Kind == types.RawPtr || t.Kind == types.Ref && t.Mut) {
			return false
		}
		t = j.Type
	}
	return true
}

func (e *fn) call(s *mir.Call) {
	g := e.g
	var params []*types.Type
	var res *types.Type
	var callee, cc, env string
	var target *mir.Func
	switch {
	case s.Sym != "":
		target = g.p.BySym[s.Sym]
		if target == nil {
			g.errorf("%s: call of unknown function %s", e.f.Sym, s.Sym)
			return
		}
		params, res = signature(target)
		if target.Extern {
			callee = "@" + quote(target.Sym)
		} else {
			callee, cc = sym(target.Sym), "fastcc "
		}
	case s.Ptr != nil:
		ft := s.Ptr.Type
		var fv string
		if ft.Kind == types.Ref {
			ft = ft.Elem
			fv = e.operand(*s.Ptr)
		} else {
			fv = e.operandAddr(*s.Ptr)
		}
		params, res = ft.Elems, ft.Result
		callee = e.val("load ptr, ptr %s, align 8, !nonnull %s", fv, g.emptyMD())
		q := e.gep(funcTy, fv, 1)
		env = e.val("load ptr, ptr %s, align 8", q)
		cc = "fastcc "
	default:
		g.errorf("%s: call without target", e.f.Sym)
		return
	}
	if target != nil && target.Extern {
		e.externCall(s, target, params, res, callee)
		return
	}
	var args []string
	var dstPtr, tmpDst string
	sret := g.sret(res)
	if sret {
		d := s.Dst.Local
		t := e.f.PlaceType(s.Dst)
		// Write straight into the destination if nothing else can see it.
		if !isVoid(t) && len(s.Dst.Proj) == 0 && !e.taken[d] && !mentions(s.Args, d) {
			dstPtr = e.locals[d]
			args = append(args, fmt.Sprintf("ptr noalias sret(%s) %s", g.ty(res), dstPtr))
		} else {
			tmpDst = e.slot(res)
			args = append(args, fmt.Sprintf("ptr noalias sret(%s) %s", g.ty(res), tmpDst))
		}
	}
	for i, o := range s.Args {
		if i >= len(params) {
			g.errorf("%s: too many arguments to %s", e.f.Sym, s.Sym)
			return
		}
		t := params[i]
		switch g.pass(t) {
		case passPair:
			p, n := e.pairParts(o)
			args = append(args, "ptr "+p, "i64 "+n)
		case passPtr:
			// A moved local is dead afterwards, so the callee can have it.
			if o.Kind == mir.OpMove && len(o.Place.Proj) == 0 && !e.taken[o.Place.Local] && o.Place.Local != 0 {
				args = append(args, "ptr "+e.locals[o.Place.Local])
				continue
			}
			if t.IsCopy() && o.Kind != mir.OpConst && e.frozen(o.Place) {
				args = append(args, "ptr "+e.place(o.Place))
				continue
			}
			tmp := e.slot(t)
			e.storeOperand(o, tmp)
			args = append(args, "ptr "+tmp)
		case passValue:
			v := e.operand(o)
			args = append(args, g.regTy(t)+scalarExt(t)+" "+v)
		}
	}
	if env != "" {
		args = append(args, "ptr "+env)
	}
	ret := "void"
	if !sret && !isVoid(res) {
		ret = g.regTy(res)
	}
	line := fmt.Sprintf("call %s%s %s(%s)", cc, ret, callee, strings.Join(args, ", "))
	e.finishCall(s, res, ret, line)
	if tmpDst != "" && !isVoid(e.f.PlaceType(s.Dst)) {
		e.copyMem(e.place(s.Dst), tmpDst, res)
	}
}

func (e *fn) finishCall(s *mir.Call, res *types.Type, ret, line string) {
	if ret == "void" {
		e.ins("%s", line)
	} else {
		v := e.val("%s", line)
		if t := e.f.PlaceType(s.Dst); !isVoid(t) {
			e.store(v, e.place(s.Dst), res)
		}
	}
	if res.Kind == types.Never {
		e.ins("unreachable")
		e.term = true
	}
}

// ---- extern C ----

// externParams lists the C parameters for one Alloy parameter type.
func (g *gen) externType(t *types.Type) (tys []string) {
	switch {
	case isVoid(t):
		return nil
	case isPair(t):
		return []string{"ptr", "i64"}
	case t.Kind == types.String || t.Kind == types.List || isMutList(t):
		return []string{"ptr", "i64"}
	case g.isScalar(t):
		return []string{g.regTy(t) + scalarExt(t)}
	}
	g.errorf("extern function: %s cannot cross to C", t)
	return []string{"ptr"}
}

// isMutList: a mut []T, which C writes the elements of and can't grow.
func isMutList(t *types.Type) bool {
	return t.Kind == types.Ref && t.Mut && t.Elem.Kind == types.List
}

func (g *gen) declareExtern(f *mir.Func) {
	if d, ok := rtDecls[f.Sym]; ok {
		g.declare(f.Sym, d)
		return
	}
	params, res := signature(f)
	var ps []string
	for _, t := range params {
		ps = append(ps, g.externType(t)...)
	}
	ret := "void"
	if !isVoid(res) {
		if !g.isScalar(res) {
			g.errorf("extern function %s: cannot return %s from C", f.Sym, res)
		}
		ret = strings.TrimSpace(scalarExt(res) + " " + g.regTy(res))
	}
	attrs := " nounwind"
	if res.Kind == types.Never {
		attrs += " noreturn"
	}
	g.declare(f.Sym, fmt.Sprintf("declare %s @%s(%s)%s", ret, quote(f.Sym), strings.Join(ps, ", "), attrs))
}

func (e *fn) externCall(s *mir.Call, f *mir.Func, params []*types.Type, res *types.Type, callee string) {
	g := e.g
	var args []string
	for i, o := range s.Args {
		t := params[i]
		switch {
		case isVoid(t):
		case isPair(t) || t.Kind == types.String || t.Kind == types.List || isMutList(t):
			p, n := e.pairParts(o)
			args = append(args, "ptr "+p, "i64 "+n)
		default:
			v := e.operand(o)
			args = append(args, g.regTy(t)+scalarExt(t)+" "+v)
		}
	}
	ret := "void"
	if !isVoid(res) {
		ret = g.regTy(res)
	}
	e.finishCall(s, res, ret, fmt.Sprintf("call %s %s(%s)", ret, callee, strings.Join(args, ", ")))
}

// ---- func values ----

func (e *fn) funcVal(r *mir.FuncVal, dst func() string) {
	g := e.g
	target := g.p.BySym[r.Sym]
	if target == nil {
		g.errorf("%s: func value of unknown function %s", e.f.Sym, r.Sym)
		return
	}
	code := sym(r.Sym)
	if !target.IsClosure {
		code = g.shim(target)
	}
	env := "null"
	if r.Env.Type != nil {
		env = e.operand(r.Env)
	}
	drop := "null"
	if r.EnvDrop != "" {
		if g.p.BySym[r.EnvDrop] != nil {
			drop = sym(r.EnvDrop)
		} else if r.Env.Type != nil && r.Env.Type.Elem != nil {
			drop = g.envDropGlue(r.EnvDrop, r.Env.Type.Elem)
		}
	}
	d := dst()
	e.ins("store ptr %s, ptr %s, align 8", code, d)
	q := e.gep(funcTy, d, 1)
	e.ins("store ptr %s, ptr %s, align 8", env, q)
	q = e.gep(funcTy, d, 2)
	e.ins("store ptr %s, ptr %s, align 8", drop, q)
}

// abiForward is the parameter list and matching arguments of a function that
// only forwards to f.
func (g *gen) abiForward(f *mir.Func) (params, args []string, ret string) {
	ps, res := signature(f)
	ret = "void"
	if g.sret(res) {
		params = append(params, fmt.Sprintf("ptr noalias sret(%s) %%ret", g.ty(res)))
		args = append(args, fmt.Sprintf("ptr sret(%s) %%ret", g.ty(res)))
	} else if !isVoid(res) {
		ret = g.regTy(res)
	}
	add := func(ty string) {
		n := fmt.Sprintf("%%p%d", len(params))
		params = append(params, ty+" "+n)
		args = append(args, ty+" "+n)
	}
	for _, t := range ps {
		switch g.pass(t) {
		case passPair:
			add("ptr")
			add("i64")
		case passPtr:
			add("ptr")
		case passValue:
			add(g.regTy(t) + scalarExt(t))
		}
	}
	return
}

func (g *gen) forward(name, cc string, f *mir.Func, extra string) {
	params, args, ret := g.abiForward(f)
	if extra != "" {
		params = append(params, extra)
	}
	call := fmt.Sprintf("call fastcc %s %s(%s)", ret, sym(f.Sym), strings.Join(args, ", "))
	body := "  " + call + "\n  ret void\n"
	if ret != "void" {
		body = fmt.Sprintf("  %%r = %s\n  ret %s %%r\n", call, ret)
	}
	attr, body := g.glueDebug(body)
	fmt.Fprintf(&g.out, "\ndefine internal %s%s %s(%s) #0%s {\n%s}\n", cc, ret, name, strings.Join(params, ", "), attr, body)
}

// shim makes a plain function callable as a func value.
func (g *gen) shim(f *mir.Func) string {
	name := "@" + quote("shim."+f.Sym)
	if !g.helpers[name] {
		g.helpers[name] = true
		g.forward(name, "fastcc ", f, "ptr %env")
	}
	return name
}

// cfunc is a C-callable version of a function, for the runtime.
func (g *gen) cfunc(f *mir.Func) string {
	if f.Extern {
		return "@" + quote(f.Sym)
	}
	name := "@" + quote("c."+f.Sym)
	if !g.helpers[name] {
		g.helpers[name] = true
		g.forward(name, "", f, "")
	}
	return name
}
