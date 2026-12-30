package check

import (
	"fmt"

	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/hir"
	"github.com/anicoll/alloy/types"
)

// Interface values (SPEC 4.1). An interface type is a Struct marked Iface, so
// that moves, borrows and drops of its values follow the ordinary rules. Its
// methods are generated stubs that call through the vtable, and a vtable entry
// is a generated thunk that calls the concrete method. Generic code that takes
// an interface as constraint is therefore also usable with an interface value.

type ifaceInfo struct {
	obj     *typeObj
	decl    *ast.InterfaceType
	all     []boundMethod // in vtable order
	methods map[string]*methodHit
}

func (c *checker) isIface(t *types.Type) bool {
	return t != nil && t.Named != nil && t.Named.Iface
}

// ifaceType fills in a freshly interned interface type.
func (c *checker) ifaceType(t *types.Type, o *typeObj, it *ast.InterfaceType, s *tscope) {
	raw := c.U.RawPtr(c.tByte)
	t.Named.Iface, t.Named.DropFn = true, "$iface"
	t.Named.Fields = []types.Field{{Name: "$data", Type: raw}, {Name: "$vt", Type: raw}}
	info := &ifaceInfo{obj: o, decl: it, methods: map[string]*methodHit{}}
	c.ifaces[t] = info
	var cons []boundCon
	info.all, cons = c.ifaceMethods(o, s)
	for _, b := range cons {
		c.errf(b.con.Position(), "%s holds the constraint %s, so it can only be a constraint, not the type of a value", o.d.Name, typeString(b.con))
	}
	seen := map[string]bool{}
	for _, m := range it.Methods {
		switch {
		case seen[m.Name]:
			c.errf(m.Pos, "%s is declared twice in %s", m.Name, o.d.Name)
		case m.Name == "drop":
			c.errf(m.Pos, "an interface can't ask for drop: values are dropped automatically")
		}
		seen[m.Name] = true
	}
}

// ifaceMethod is the method of an interface value: a stub that dispatches.
func (c *checker) ifaceMethod(t *types.Type, name string) *methodHit {
	info := c.ifaces[t]
	if h := info.methods[name]; h != nil {
		return h
	}
	for k, b := range info.all {
		m := b.d
		if m.Name != name || name == "drop" {
			continue
		}
		mode := ast.ModeBorrow
		if m.Recv != nil {
			mode = m.Recv.Mode
		}
		recv := &ast.NamedType{Pos: m.Pos, Name: info.obj.d.Name}
		d := &ast.FuncDecl{Pos: m.Pos, Name: name, Params: m.Params, Result: m.Result,
			Recv: &ast.Param{Pos: m.Pos, Name: "self", Mode: mode, Type: recv}}
		fo := &funcObj{pkg: info.obj.pkg, file: info.obj.file, d: d, recv: recv, params: m.Params, insts: map[string]*inst{}}
		args := c.paramTypes(b.scope, m.Params)
		res := c.resolve(b.scope, m.Result)
		hf := &hir.Func{Sym: t.String() + "." + name, Pos: m.Pos, Result: res, Inline: true}
		in := &inst{obj: fo, hf: hf, params: append([]*types.Type{c.lowerParam(mode, t)}, args...), result: res}
		fo.insts[""] = in
		h := &methodHit{obj: fo}
		info.methods[name] = h
		for _, p := range in.params {
			if p == c.bad {
				fo.bad = true
			}
		}
		if !fo.bad && res != c.bad {
			c.dispatchStub(t, k, in)
		}
		return h
	}
	return &methodHit{}
}

// dispatchStub writes the body of I.m: load the method from the vtable and
// call it with the data pointer.
func (c *checker) dispatchStub(t *types.Type, k int, in *inst) {
	hf, pos := in.hf, in.hf.Pos
	f := c.synth(hf, pos)
	for i, p := range in.params {
		l := &hir.Local{Name: fmt.Sprintf("p%d", i), Type: p, Pos: pos}
		if i == 0 {
			l.Name = "self"
		}
		hf.Params = append(hf.Params, l)
	}
	variable := func(l *hir.Local) hir.Expr { return &hir.Var{T: ht(l.Type, pos), Local: l} }
	self := &hir.Borrow{T: ht(c.U.Ref(t), pos), Place: &hir.Deref{T: ht(t, pos), X: variable(hf.Params[0])}}
	fnT := c.U.Func(in.params[1:], in.result)
	// A borrow, not a value: what the call returns may point into self, and
	// must not count as pointing into a temporary of this stub.
	method := &hir.Intrinsic{T: ht(c.U.Ref(fnT), pos), Op: hir.IfaceMethod, Args: []hir.Expr{self, f.intConst(int64(k), pos)}}
	call := &hir.Call{T: ht(in.result, pos), Ptr: method}
	if c.indirect != nil {
		c.indirect[hf] = true
	}
	if c.ifaceStubs != nil {
		c.ifaceStubs[hf] = t
	}
	for _, l := range hf.Params[1:] {
		var x hir.Expr
		switch {
		case l.Type.Kind == types.Ref && l.Type.Mut:
			x = &hir.Borrow{T: ht(l.Type, pos), Place: &hir.Deref{T: ht(l.Type.Elem, pos), X: variable(l)}, Mut: true}
		case l.Type.Kind == types.Void:
			x = &hir.BlockExpr{T: ht(l.Type, pos), Block: &hir.Block{}}
		case c.isCopy(l.Type):
			x = &hir.Copy{T: ht(l.Type, pos), Place: variable(l)}
		default:
			x = &hir.Move{T: ht(l.Type, pos), Place: variable(l)}
		}
		call.Args = append(call.Args, x)
	}
	if in.result.Kind == types.Void {
		f.emit(&hir.ExprStmt{X: call, Pos: pos})
		f.finish(nil)
		return
	}
	f.finish(call)
}

type vtableKey struct{ iface, concrete *types.Type }

// vtable is the index of the method table of t used as the interface it, or
// why t can't be used as one.
func (c *checker) vtable(it, t *types.Type, pos ast.Pos) (int, string) {
	key := vtableKey{it, t}
	if i, ok := c.vtableIdx[key]; ok {
		return i, ""
	}
	if t.HoldsBorrow() {
		return 0, "it holds a borrow, and an interface value can't"
	}
	info := c.ifaces[it]
	type entry struct {
		stub *inst
		hit  *methodHit
		mut  bool
	}
	var es []entry
	for _, b := range info.all {
		m := b.d
		if m.Name == "drop" {
			return 0, "the interface is not valid"
		}
		if why, own := c.clones(t, it, m, b.scope); own {
			if why != "" {
				return 0, why
			}
			stub := c.ifaceMethod(it, m.Name)
			es = append(es, entry{stub.obj.insts[""], nil, false})
			continue
		}
		if why := c.hasMethod(t, m, b.scope); why != "" {
			return 0, why
		}
		hit := c.anyMethod(t, m.Name)
		mut := m.Recv != nil && m.Recv.Mode == ast.ModeMut
		switch hit.obj.d.Recv.Mode {
		case ast.ModeOwn:
			if !c.isCopy(t) {
				return 0, "its method " + m.Name + " takes ownership of the receiver (own), which can't be done through an interface"
			}
		case ast.ModeMut:
			if !mut && c.isPrelude(it, "__Failure") {
				return 0, fmt.Sprintf("its method Error changes the receiver; declare it as func (x %s) Error() string", c.ts(t))
			}
			if !mut {
				return 0, fmt.Sprintf("its method %s changes the receiver; declare it in the interface as: mut %s(..)", m.Name, m.Name)
			}
		}
		stub := c.ifaceMethod(it, m.Name)
		if stub.obj == nil || stub.obj.bad {
			return 0, "the interface is not valid"
		}
		es = append(es, entry{stub.obj.insts[""], hit, mut})
	}
	i := len(c.vtables)
	v := &hir.VTable{Iface: it, Concrete: t, ID: int64(t.ID())}
	c.vtables = append(c.vtables, v)
	c.vtableIdx[key] = i
	for _, e := range es {
		v.Methods = append(v.Methods, c.thunk(it, t, e.stub, e.hit, e.mut))
	}
	return i, ""
}

// clones handles an interface I that asks for clone() I: a type that can be
// cloned has it, with the clone turned into an I.
func (c *checker) clones(t, it *types.Type, m *ast.FuncDecl, s *tscope) (why string, ok bool) {
	if m.Name != "clone" || len(m.Params) > 0 || c.resolve(s, m.Result) != it {
		return "", false
	}
	if hit := c.method(t, "clone"); hit.obj != nil {
		in := c.instantiate(hit.obj, hit.env, m.Pos)
		if in.result == it {
			return "", false
		}
		res := in.result
		if len(in.params) > 1 || hit.obj.d.Recv.Mode != ast.ModeBorrow || res != t && !(c.isIface(res) && c.narrows(res, it) == "") {
			return fmt.Sprintf("its method clone must be declared as func (x %s) clone() %s", c.ts(t), c.ts(t)), true
		}
	}
	return c.whyNoClone(t, map[*types.Type]bool{}), true
}

// thunk is the vtable entry for one method: (args..., self).
func (c *checker) thunk(it, t *types.Type, stub *inst, hit *methodHit, mut bool) *hir.Func {
	pos, name := stub.hf.Pos, "clone"
	if hit != nil {
		pos, name = hit.obj.d.Pos, hit.obj.d.Name
	}
	hf := &hir.Func{Sym: "thunk$" + it.String() + "$" + t.String() + "." + name, Pos: pos, Result: stub.result}
	f := c.synth(hf, pos)
	if hit != nil {
		f.pkg, f.file = hit.obj.pkg, hit.obj.file
	}
	param := func(n string, p *types.Type) *opd {
		l := &hir.Local{Name: n, Type: p, Pos: pos}
		hf.Params = append(hf.Params, l)
		o := f.synthVar(l)
		if p.Kind == types.Ref {
			o = f.deref(o)
		}
		return o
	}
	var args []arg
	for i, p := range stub.params[1:] {
		o := param(fmt.Sprintf("p%d", i), p)
		o.fparam = i // for the shared closure analysis
		args = append(args, arg{o: o})
		c.shareEdges[paramRef{stub.hf, i + 1}] = append(c.shareEdges[paramRef{stub.hf, i + 1}], paramRef{hf, i})
	}
	// self is one pointer, so a String or List is lent through its header.
	self := c.U.Ref(t)
	if mut || t.Kind == types.String || t.Kind == types.List {
		self = c.U.RefMut(t)
	}
	recv := param("self", self)
	r := f.callMethodT(recv, name, args, nil, stub.result, pos)
	switch {
	case r.isBad(c):
		f.finish(nil)
	case stub.result.Kind == types.Void:
		f.emit(&hir.ExprStmt{X: r.x, Pos: pos})
		f.finish(nil)
	default:
		f.finish(f.use(r, stub.result, "the result of "+name))
	}
	return hf
}

// implements finds the vtable for a value of type t used as want, reporting why
// there is none.
func (f *fn) implements(o *opd, t, want *types.Type) (int, bool) {
	c := f.c
	i, why := c.vtable(want, t, o.pos)
	if why != "" {
		as := c.ts(want)
		if c.isPrelude(want, "__Failure") {
			as = "an error"
		}
		f.errf(o.pos, "%s can't be used as %s: %s", c.ts(t), as, why)
		return 0, false
	}
	for _, m := range c.vtables[i].Methods {
		f.dep(m)
		if c.boxDeps[f.hf] == nil {
			c.boxDeps[f.hf] = map[*hir.Func]bool{}
		}
		c.boxDeps[f.hf][m] = true
	}
	c.boxed[f.hf] = append(c.boxed[f.hf], boxing{t, want})
	return i, true
}

// toIface converts a value into an interface value, moving it to the heap. It
// returns nil if o already is one of that type (or a borrow of one).
func (f *fn) toIface(o *opd, want *types.Type, what string) hir.Expr {
	c := f.c
	if o.cv != nil {
		x := f.toValue(o)
		o = val(x, x.Type(), o.pos)
	}
	t := o.t
	for t.Kind == types.Ref {
		t = t.Elem
	}
	if t == want {
		return nil
	}
	if o.borrows {
		f.errf(o.pos, "%s holds a borrow, so it can't become %s", o.text(), an(c.ts(want)))
		return c.badOpd(o.pos).x
	}
	if c.isIface(t) {
		return f.convertIface(o, t, want, what)
	}
	i, ok := f.implements(o, t, want)
	if !ok {
		return c.badOpd(o.pos).x
	}
	x := f.use(o, t, what)
	if x.Type() == c.bad {
		return x
	}
	return &hir.Intrinsic{T: ht(want, o.pos), Op: hir.IfaceMake, Args: []hir.Expr{x, f.intConst(int64(i), o.pos)}}
}

// lendIface passes a concrete value to a parameter that borrows an interface
// value. A variable or part of one is lent without allocating. ok is false if
// no conversion is involved.
func (f *fn) lendIface(o *opd, want *types.Type, what string) (x hir.Expr, ok bool) {
	c := f.c
	it := want.Elem
	if o.cv == nil {
		t := o.t
		for t != nil && (t.Kind == types.Ref || t.Kind == types.Box) {
			if t == it {
				break
			}
			t = t.Elem
		}
		if t == it {
			return nil, false
		}
	}
	bad := c.badOpd(o.pos).x
	if o.cv != nil || !o.place && o.t.Kind != types.Ref {
		// A temporary: give it a box of its own.
		if want.Mut && !o.tempOK {
			f.errf(o.pos, "%s is changed by the call, so it must be a variable of type %s", what, c.ts(it))
			return bad, true
		}
		v := f.toIface(o, it, what)
		if v.Type() == c.bad {
			return v, true
		}
		return f.borrow(val(v, it, o.pos), want.Mut), true
	}
	o = f.noRef(o)
	switch {
	case want.Mut:
		f.errf(o.pos, "%s may replace the value, so it needs a variable of type %s, not %s", what, c.ts(it), c.ts(o.t))
		return bad, true
	case f.noLend > 0:
		f.errf(o.pos, "go and defer can't lend %s as %s", o.text(), an(c.ts(it))).Help =
			"store it in a variable first: var v " + c.ts(it) + " = " + o.text()
		return bad, true
	}
	if c.isIface(o.t) {
		return f.lendConverted(o, it), true
	}
	i, found := f.implements(o, o.t, it)
	if !found {
		return bad, true
	}
	lent := f.borrow(o, false)
	return &hir.Intrinsic{T: ht(want, o.pos), Op: hir.IfaceRef, Args: []hir.Expr{lent, f.intConst(int64(i), o.pos)}}, true
}

// implicitEnv binds the type parameters that interface parameters of fo stand
// for, when fo is used to implement the interface method m.
func (c *checker) implicitEnv(hit *methodHit, m *ast.FuncDecl, is *tscope) (map[string]*types.Type, bool) {
	env := map[string]*types.Type{}
	for k, v := range hit.env {
		env[k] = v
	}
	for i, p := range hit.obj.params {
		if nt, ok := p.Type.(*ast.NamedType); ok && len(nt.Name) > 0 && nt.Name[0] == '$' && i < len(m.Params) {
			env[nt.Name] = c.resolve(is, m.Params[i].Type)
		}
	}
	for _, tp := range hit.obj.tparams {
		if env[tp.name] == nil {
			return nil, false
		}
	}
	return env, true
}
