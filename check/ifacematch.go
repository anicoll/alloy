package check

import (
	"strings"

	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/hir"
	"github.com/anicoll/alloy/types"
)

// Type patterns: match s { c Circle => .., _ => .. } on an interface value. The
// arms test the type id in the vtable. While arms and guards look inside, the
// matched value stays borrowed through one hidden reference, so nothing can put
// a value of another type there.
//
// In an instance of a generic function (which includes every function with an
// interface parameter) the matched value can have a concrete type. Then the
// arms are chosen here, and those that can't match are only type-checked.

type typeMatch struct {
	f      *fn
	x      hir.Expr
	t      *types.Type
	src    matchSrc
	static bool
	// The subject is an interface whose type the instance chose, so arms
	// for types it can never hold are dropped, not reported.
	skip bool
	bad  bool
	arms []typeArm

	ref   *hir.Local // the hidden borrow; its type is known last
	owned *hir.Local // the value, when it was matched by value
	mut   bool
}

type typeArm struct {
	dead bool
	// A shape pattern that doesn't fit: the arm isn't checked at all.
	unchecked bool
	any       bool                    // matches every value
	when      bool                    // has a guard
	test      func() hir.Expr         // an extra condition (interface patterns)
	guard     func() hir.Expr         // the source's guard
	body      func(hir.Expr) hir.Expr // adds the binding to the body
}

// an is a type's name with a or an in front.
func an(name string) string {
	if strings.IndexByte("aeio", name[0]) >= 0 {
		return "an " + name
	}
	return "a " + name
}

func (f *fn) notIface(t *types.Type) string {
	if f.c.isIface(t) || f.c.isPrelude(t, "error") {
		return "a type pattern can't be inside another pattern; bind the part to a name and match on that"
	}
	return "a type pattern needs an interface value, not " + an(f.c.ts(t))
}

// typePattern splits a pattern that names a type into the type and the binding.
func (f *fn) typePattern(p ast.Pattern) (ast.TypeExpr, ast.Pattern) {
	wild := &ast.WildPat{Pos: p.Position()}
	switch p := p.(type) {
	case *ast.TypePat:
		return p.Type, p.Bind
	case *ast.BindPat:
		if !f.hasVar(p.Name) && f.c.isTypeName(&f.tscope, p.Name) {
			return &ast.NamedType{Pos: p.Pos, Name: p.Name}, wild
		}
	case *ast.VariantPat:
		if nt, ok := p.Enum.(*ast.NamedType); ok && nt.Pkg == "" && len(nt.Args) == 0 && p.Args == nil && f.file != nil && f.file.imports[nt.Name] != nil {
			return &ast.NamedType{Pos: p.Pos, Pkg: nt.Name, Name: p.Name}, wild
		}
	}
	return nil, nil
}

// typeMatcher is not nil if the patterns look at the type of an interface value.
func (f *fn) typeMatcher(x hir.Expr, t *types.Type, src matchSrc, pats []ast.Pattern) *typeMatch {
	c := f.c
	if t == c.bad {
		return nil
	}
	// What the instance chose the type of: an enclosing type argument, or
	// f.value in a fields round (SPEC 4.3).
	static, skip := false, false
	if !c.isIface(t) && !c.isPrelude(t, "error") {
		for _, a := range f.env {
			static = static || a == t
		}
		static = static || src.static
		if !static {
			return nil
		}
	} else {
		skip = src.static || f.typeArg(t)
	}
	found := false
	for _, p := range pats {
		alts := []ast.Pattern{p}
		if o, ok := p.(*ast.OrPat); ok {
			alts = o.Alts
		}
		for _, a := range alts {
			te, _ := f.typePattern(a)
			found = found || te != nil
		}
	}
	if !found {
		return nil
	}
	return &typeMatch{f: f, x: x, t: t, src: src, static: static, skip: skip, arms: make([]typeArm, len(pats)),
		ref: &hir.Local{Name: "subject", Pos: x.(interface{ Position() ast.Pos }).Position()}}
}

func (m *typeMatch) fail(p ast.Pattern, format string, args ...any) hir.Pat {
	return m.failHelp(p, "", format, args...)
}

func (m *typeMatch) failHelp(p ast.Pattern, help, format string, args ...any) hir.Pat {
	m.bad = true
	m.f.errf(p.Position(), format, args...).Help = help
	m.f.quietly(func() { m.f.bindAll(p) })
	return nil
}

// guard checks the guard of arm i, whose bindings are read-only.
func (m *typeMatch) guard(i int, p ast.Pattern, e ast.Expr) {
	f, c := m.f, m.f.c
	f.push()
	defer f.pop()
	ro := matchSrc{ro: "a guard can't change what is being matched"}
	sub := &typeMatch{f: f, x: m.x, t: m.t, src: ro, static: m.static, skip: m.skip, arms: make([]typeArm, 1), ref: m.ref}
	n := len(c.d.Diags)
	sub.pattern(0, p)
	c.dropFnDiags(n) // reported with the arm
	g := f.cond(e, "a guard")
	if g.isBad(c) || sub.bad {
		m.bad = true
		return
	}
	x := f.toValue(g)
	m.arms[i].guard = func() hir.Expr { return sub.arms[0].body(x) }
}

// pattern checks the pattern of arm i and declares its name. The result matches
// the type id.
func (m *typeMatch) pattern(i int, p ast.Pattern) hir.Pat {
	f, c := m.f, m.f.c
	a := &m.arms[i]
	a.body = func(x hir.Expr) hir.Expr { return x }
	if or, ok := p.(*ast.OrPat); ok {
		h := &hir.OrPat{}
		a.dead = m.static
		for _, alt := range or.Alts {
			te, b := f.typePattern(alt)
			if te == nil {
				return m.fail(alt, "the alternatives must be types")
			}
			if _, wild := b.(*ast.WildPat); !wild {
				return m.fail(alt, "the alternatives of a | b can't bind names")
			}
			if f.shape(te) != nil {
				return m.fail(alt, "a shape pattern needs an arm of its own")
			}
			if why := f.badShape(te); why != "" {
				return m.fail(alt, "%s", why)
			}
			ct := c.resolve(&f.tscope, te)
			if ct == c.bad {
				m.bad = true
				return nil
			}
			if m.static {
				if m.matches(ct, p) {
					a.dead, a.any = false, true
				}
				continue
			}
			if c.isIface(ct) {
				return m.fail(alt, "an interface can't be an alternative; give it an arm of its own")
			}
			if m.never(ct, alt) {
				continue
			}
			x := m.idPattern(alt, ct)
			if x == nil {
				return nil
			}
			h.Alts = append(h.Alts, x)
		}
		if !m.static && len(h.Alts) == 0 {
			a.dead = true
			return &hir.WildPat{}
		}
		return h
	}
	te, b := f.typePattern(p)
	if te == nil {
		switch p.(type) {
		case *ast.WildPat, *ast.BindPat:
			te, b = nil, p
		default:
			return m.fail(p, "%s is matched by type: write c Circle, or _", an(c.ts(m.t)))
		}
	}
	ct := m.t
	if te != nil {
		if fits := f.shape(te); fits != nil {
			return m.shapeArm(a, p, b, fits)
		}
		if why := f.badShape(te); why != "" {
			return m.fail(p, "%s", why)
		}
		if ct = c.resolve(&f.tscope, te); ct == c.bad {
			m.bad = true
			f.bindAll(b)
			return nil
		}
	}
	if m.static {
		return m.staticArm(a, b, ct)
	}
	if ct != m.t && !c.isIface(ct) && m.never(ct, p) {
		return m.deadArm(a, b, ct)
	}
	var h hir.Pat = &hir.WildPat{}
	switch {
	case ct == m.t:
		a.any = true
	case c.isIface(ct) && c.isIface(m.t) && c.narrows(m.t, ct) == "": // every value has it
		a.any = true
	case c.isIface(ct):
		a.test = func() hir.Expr {
			vt := f.callHIR(m.ref.Pos, c.convTable(c.failure(m.t), ct), m.inner(false))
			null := &hir.Repeat{T: ht(vt.Type(), m.ref.Pos)}
			return &hir.Binary{T: ht(c.tBool, m.ref.Pos), Op: "!=", X: vt, Y: null}
		}
	default:
		if h = m.idPattern(p, ct); h == nil {
			return nil
		}
	}
	if b, ok := b.(*ast.BindPat); ok {
		m.bind(a, b, ct)
	}
	return h
}

func (m *typeMatch) idPattern(p ast.Pattern, ct *types.Type) hir.Pat {
	c := m.f.c
	if ct.Kind == types.Box && c.isPrelude(m.t, "error") {
		return m.failHelp(p, "write "+c.ts(ct.Elem)+", without the *", "an error never holds %s", an(c.ts(ct)))
	}
	if _, why := c.vtable(c.failure(m.t), ct, p.Position()); why != "" {
		m.fail(p, "%s never holds %s: %s", an(c.ts(m.t)), an(c.ts(ct)), why)
		return nil
	}
	return &hir.ConstPat{Value: &hir.Const{T: ht(c.tInt, p.Position()), V: int64(ct.ID())}}
}

// reborrow is the matched value, borrowed through the hidden reference.
func (m *typeMatch) reborrow(mut bool) hir.Expr {
	u, pos := m.f.c.U, m.ref.Pos
	t := u.Ref(m.t)
	if mut {
		t = u.RefMut(m.t)
	}
	return &hir.Borrow{T: ht(t, pos), Mut: mut, Place: &hir.Deref{T: ht(m.t, pos), X: &hir.Var{T: ht(m.ref.Type, pos), Local: m.ref}}}
}

// failure is the interface whose value an error holds; other interfaces are
// their own.
func (c *checker) failure(t *types.Type) *types.Type {
	if c.isPrelude(t, "error") {
		return c.preludeType(ast.Pos{}, "__Failure")
	}
	return t
}

// inner borrows the interface value that is looked at: the matched value, or
// what the matched error holds.
func (m *typeMatch) inner(mut bool) hir.Expr {
	f, c := m.f, m.f.c
	if !c.isPrelude(m.t, "error") {
		return m.reborrow(mut)
	}
	it, name := c.failure(m.t), "__failure"
	from, to := c.U.Ref(m.t), c.U.Ref(it)
	if mut {
		from, to, name = c.U.RefMut(m.t), c.U.RefMut(it), "__failure_mut"
	}
	h := c.make1(name, from, to, func(f *fn, self *opd) hir.Expr {
		body := f.deref(f.field(self, 0))
		return f.borrow(f.field(body, 1), mut)
	})
	return f.callHIR(m.ref.Pos, h, m.reborrow(mut))
}

// takeInner takes the interface value out, dropping the context of an error.
func (m *typeMatch) takeInner() hir.Expr {
	if !m.f.c.isPrelude(m.t, "error") {
		return m.takeOwned()
	}
	pos := m.ref.Pos
	return m.f.toValue(m.f.preludeCall(pos, "__take_failure", val(m.takeOwned(), m.t, pos)))
}

func (m *typeMatch) takeOwned() hir.Expr {
	return &hir.Move{T: ht(m.t, m.ref.Pos), Place: &hir.Var{T: ht(m.t, m.ref.Pos), Local: m.owned}}
}

// bind declares b as the value inside, of type ct.
func (m *typeMatch) bind(a *typeArm, b *ast.BindPat, ct *types.Type) {
	f, c, pos := m.f, m.f.c, b.Pos
	h, ok := f.bindPattern(b, ct, m.src).(*hir.BindPat)
	if !ok {
		m.bad = true
		return
	}
	iface := c.isIface(ct) && ct != m.t
	if h.Mode == hir.BindRefMut {
		m.mut = true
		f.scope.vars[b.Name].recast = iface
	}
	if h.Mode == hir.BindMove && m.owned == nil {
		m.owned = &hir.Local{Name: "matched", Type: m.t, Pos: m.ref.Pos}
	}
	a.body = func(x hir.Expr) hir.Expr {
		var init hir.Expr
		var stmts []hir.Stmt
		mut := h.Mode == hir.BindRefMut
		switch {
		case h.Mode == hir.BindMove && ct == m.t:
			init = m.takeOwned()
		case h.Mode == hir.BindMove && iface:
			init = f.callHIR(pos, c.convOwned(c.failure(m.t), ct), m.takeInner())
		case h.Mode == hir.BindMove:
			init = f.callHIR(pos, c.takeConcrete(c.failure(m.t), ct), m.takeInner())
		case ct == m.t:
			init = m.reborrow(mut)
		case iface:
			// The table first: a value that is borrowed to change it can't be read.
			vt := &hir.Local{Name: "vt", Type: c.U.RawPtr(c.tByte), Pos: pos}
			stmts = append(stmts, &hir.Let{Local: vt, Init: f.callHIR(pos, c.convTable(c.failure(m.t), ct), m.inner(false)), Pos: pos})
			init = &hir.Intrinsic{T: ht(h.Local.Type, pos), Op: hir.IfaceRecast, Args: []hir.Expr{m.inner(mut), &hir.Var{T: ht(vt.Type, pos), Local: vt}}}
		default:
			init = f.callHIR(pos, c.asConcrete(c.failure(m.t), ct, mut), m.inner(mut))
			if h.Mode == hir.BindCopy {
				init = &hir.Copy{T: ht(ct, pos), Place: &hir.Deref{T: ht(ct, pos), X: init}}
			}
		}
		return &hir.BlockExpr{T: ht(x.Type(), pos), Value: x,
			Block: &hir.Block{Stmts: append(stmts, &hir.Let{Local: h.Local, Init: init, Pos: pos, Extend: h.Local.Type.HoldsBorrow()})}}
	}
}

// matches reports whether the concrete type of a static match fits ct.
func (m *typeMatch) matches(ct *types.Type, p ast.Pattern) bool {
	c := m.f.c
	if ct == m.t {
		return true
	}
	if !c.isIface(ct) {
		return false
	}
	_, why := c.vtable(ct, m.t, p.Position())
	return why == ""
}

func (m *typeMatch) staticArm(a *typeArm, b ast.Pattern, ct *types.Type) hir.Pat {
	f := m.f
	if m.matches(ct, b) {
		a.any = true
		if b, ok := b.(*ast.BindPat); ok {
			h := f.bindPattern(b, m.t, m.src)
			m.bad = m.bad || h == nil
			return h
		}
		return &hir.WildPat{}
	}
	return m.deadArm(a, b, ct)
}

// shapeArm is the arm of a shape pattern.
func (m *typeMatch) shapeArm(a *typeArm, p ast.Pattern, b ast.Pattern, fits func(*types.Type) bool) hir.Pat {
	f, c := m.f, m.f.c
	switch {
	case m.static && fits(m.t):
		a.any = true
		if b, ok := b.(*ast.BindPat); ok {
			h := f.bindPattern(b, m.t, m.src)
			m.bad = m.bad || h == nil
			return h
		}
	case m.static || m.skip: // an interface is none of these
		a.dead, a.unchecked = true, true
	default:
		return m.fail(p, "this asks what a type parameter or f.value stands for, not what %s holds", an(c.ts(m.t)))
	}
	return &hir.WildPat{}
}

// never reports an arm that skip drops: no value of m.t holds a ct.
func (m *typeMatch) never(ct *types.Type, p ast.Pattern) bool {
	c := m.f.c
	if !m.skip {
		return false
	}
	if ct.Kind == types.Box && c.isPrelude(m.t, "error") {
		return true
	}
	_, why := c.vtable(c.failure(m.t), ct, p.Position())
	return why != ""
}

func (m *typeMatch) deadArm(a *typeArm, b ast.Pattern, ct *types.Type) hir.Pat {
	f, c := m.f, m.f.c
	a.dead = true
	if b, ok := b.(*ast.BindPat); ok { // the body is still checked
		t := ct
		if !m.src.move && !c.isCopy(ct) {
			if t = c.U.Ref(ct); m.src.ro == "" {
				t = c.U.RefMut(ct)
			}
		}
		f.declare(b.Name, t, b.Pos).noUse = true
	}
	return &hir.WildPat{}
}

func (m *typeMatch) exhaustive() bool {
	for _, a := range m.arms {
		if a.any && a.guard == nil && !a.when {
			return true
		}
	}
	return false
}

// finish puts bindings and guards into the arms of h and emits what they need.
func (m *typeMatch) finish(h *hir.Match) {
	f, c := m.f, m.f.c
	var arms []*hir.Arm
	var info []typeArm
	for i, a := range h.Arms {
		if !m.arms[i].dead {
			arms, info = append(arms, a), append(info, m.arms[i])
		}
	}
	h.Arms = arms
	if m.static {
		return
	}
	pos := m.ref.Pos
	m.ref.Type = c.U.Ref(m.t)
	if m.mut {
		m.ref.Type = c.U.RefMut(m.t)
	}
	if m.src.move {
		if m.owned == nil {
			m.owned = &hir.Local{Name: "matched", Type: m.t, Pos: pos}
		}
		f.emit(&hir.Let{Local: m.owned, Init: m.x, Pos: pos})
		m.x = &hir.Var{T: ht(m.t, pos), Local: m.owned}
	}
	f.emit(&hir.Let{Local: m.ref, Init: &hir.Borrow{T: ht(m.ref.Type, pos), Place: m.x, Mut: m.mut}, Pos: pos, Extend: true})
	id := &hir.Local{Name: "type", Type: c.tInt, Pos: pos}
	f.emit(&hir.Let{Local: id, Init: intr(c.tInt, pos, hir.IfaceTypeID, m.inner(false)), Pos: pos})
	h.X, h.ByMove = &hir.Var{T: ht(c.tInt, pos), Local: id}, false
	for i, a := range h.Arms {
		ta := &info[i]
		if ta.test != nil {
			a.Guard = ta.test()
		}
		if ta.guard != nil {
			a.Guard = f.and(a.Guard, ta.guard(), pos)
		}
		a.Body = ta.body(a.Body)
	}
}

// single is a match with one pattern: if c Circle := s { then } else { els }.
func (m *typeMatch) single(p ast.Pattern, pos ast.Pos, block *ast.Block, then func() hir.Expr, els hir.Expr) {
	f, c := m.f, m.f.c
	deps := len(f.deps)
	f.push()
	hp := m.pattern(0, p)
	var body hir.Expr
	f.noteArm(Span{block.Pos, block.End}, !m.arms[0].unchecked)
	if m.arms[0].unchecked {
		f.skipped(block)
	} else {
		body = then()
	}
	f.pop()
	if m.bad {
		return
	}
	if m.arms[0].dead {
		f.deps = f.deps[:deps]
		f.emit(&hir.ExprStmt{X: els, Pos: pos})
		return
	}
	mt := c.tVoid
	if body.Type().Kind == types.Never && els.Type().Kind == types.Never {
		mt = c.tNever
	}
	h := &hir.Match{T: ht(mt, pos), X: m.x, ByMove: m.src.move, Exhaustive: true, Arms: []*hir.Arm{{Pat: hp, Body: body}}}
	m.finish(h)
	if !m.exhaustive() {
		h.Arms = append(h.Arms, &hir.Arm{Pat: &hir.WildPat{}, Body: els})
	}
	f.emit(&hir.ExprStmt{X: h, Pos: pos})
}

// ---- generated functions ----

// make1 builds a function of one parameter once.
func (c *checker) make1(kind string, p, res *types.Type, body func(f *fn, self *opd) hir.Expr) *hir.Func {
	sym := kind + "$" + p.String() + "$" + res.String()
	if h := c.gen[sym]; h != nil {
		return h
	}
	h := &hir.Func{Sym: sym, Result: res, Inline: true}
	if res.Kind == types.Ref {
		// The body goes through a raw pointer, which the borrow checker doesn't follow.
		h.Lends = hir.NewLends(1)
		h.Lends.Written, h.Lends.Result[0] = true, hir.Itself|hir.Inside
	}
	c.gen[sym] = h
	f := c.synth(h, h.Pos)
	l := &hir.Local{Name: "self", Type: p}
	h.Params = []*hir.Local{l}
	o := f.synthVar(l)
	if p.Kind == types.Ref {
		o = f.deref(o)
	}
	f.finish(body(f, o))
	return h
}

func (f *fn) ifaceData(self *opd, ct *types.Type) hir.Expr {
	return &hir.Conv{T: ht(f.c.U.RawPtr(ct), self.pos), X: f.take(f.field(self, 0), "")}
}

// asConcrete borrows the value inside, whose type the caller has tested.
func (c *checker) asConcrete(it, ct *types.Type, mut bool) *hir.Func {
	from, to := c.U.Ref(it), c.U.Ref(ct)
	if mut {
		from, to = c.U.RefMut(it), c.U.RefMut(ct)
	}
	return c.make1("as", from, to, func(f *fn, self *opd) hir.Expr {
		return &hir.Borrow{T: ht(to, self.pos), Mut: mut, Place: &hir.Deref{T: ht(ct, self.pos), X: f.ifaceData(self, ct)}}
	})
}

// takeConcrete moves the value out and frees its box.
func (c *checker) takeConcrete(it, ct *types.Type) *hir.Func {
	return c.make1("take", it, ct, func(f *fn, self *opd) hir.Expr {
		pos := self.pos
		p := f.hidden("p", val(f.ifaceData(self, ct), c.U.RawPtr(ct), pos))
		v := f.hidden("v", val(intr(ct, pos, hir.PtrLoad, f.take(p, "")), ct, pos))
		f.emit(&hir.ExprStmt{Pos: pos, X: intr(c.tVoid, pos, hir.MemFree, f.take(p, ""), f.intConst(1, pos))})
		f.emit(&hir.ExprStmt{Pos: pos, X: intr(c.tVoid, pos, hir.Forget, f.moveOf(self).x)})
		return f.take(v, "")
	})
}

// ---- from one interface to another ----

// ifaceConv finds the vtable of a value of interface from as interface to. The
// whole program is known when its body is written, so it is a switch over the
// types that are ever used as from.
type ifaceConv struct {
	from, to *types.Type
	fn       *hir.Func
}

func (c *checker) convTable(from, to *types.Type) *hir.Func {
	sym := "vtable$" + from.String() + "$" + to.String()
	if h := c.gen[sym]; h != nil {
		return h
	}
	h := &hir.Func{Sym: sym, Result: c.U.RawPtr(c.tByte), Params: []*hir.Local{{Name: "self", Type: c.U.Ref(from)}}, Body: &hir.Block{}}
	c.gen[sym] = h
	c.deps[h] = []*hir.Func{}
	c.convs = append(c.convs, &ifaceConv{from, to, h})
	return h
}

// finishConvs writes the bodies of the conversions. Looking for vtables can
// instantiate functions, which can use more types as interfaces.
func (c *checker) finishConvs() {
	for n := -1; n != len(c.vtables)+len(c.convs); {
		n = len(c.vtables) + len(c.convs)
		for i := 0; i < len(c.convs); i++ {
			for _, v := range c.vtables {
				if v.Iface == c.convs[i].from {
					c.vtable(c.convs[i].to, v.Concrete, ast.Pos{})
				}
			}
		}
		c.drain()
	}
	for _, cv := range c.convs {
		f := c.synth(cv.fn, ast.Pos{})
		pos := ast.Pos{}
		raw := cv.fn.Result
		id := f.hidden("id", val(intr(c.tInt, pos, hir.IfaceTypeID, f.readLocal(cv.fn.Params[0], pos)), c.tInt, pos))
		m := &hir.Match{T: ht(raw, pos), X: id.x, Exhaustive: true}
		for _, v := range c.vtables {
			if v.Iface != cv.from || c.isPrelude(v.Concrete, "__Plain") { // a text is no value to ask
				continue
			}
			i, why := c.vtable(cv.to, v.Concrete, pos)
			if why != "" {
				continue
			}
			for _, t := range c.vtables[i].Methods {
				f.dep(t)
			}
			m.Arms = append(m.Arms, &hir.Arm{Pat: &hir.ConstPat{Value: &hir.Const{T: ht(c.tInt, pos), V: v.ID}},
				Body: intr(raw, pos, hir.VTablePtr, f.intConst(int64(i), pos))})
		}
		m.Arms = append(m.Arms, &hir.Arm{Pat: &hir.WildPat{}, Body: &hir.Repeat{T: ht(raw, pos)}})
		f.finish(m)
	}
}

// convOwned turns a value of one interface into one of another that it is known
// to implement, without moving what is inside.
func (c *checker) convOwned(from, to *types.Type) *hir.Func {
	return c.make1("conv", from, to, func(f *fn, self *opd) hir.Expr {
		pos := self.pos
		data := f.hidden("data", f.field(self, 0))
		vt := f.hidden("vt", val(f.callHIR(pos, c.convTable(from, to), f.borrow(self, false)), c.U.RawPtr(c.tByte), pos))
		f.emit(&hir.ExprStmt{Pos: pos, X: intr(c.tVoid, pos, hir.Forget, f.moveOf(self).x)})
		return &hir.StructLit{T: ht(to, pos), Fields: []hir.Expr{f.take(data, ""), f.take(vt, "")}}
	})
}

// narrows reports why not every value of interface from is also a to.
func (c *checker) narrows(from, to *types.Type) string {
	info := c.ifaces[to]
	for _, b := range info.all {
		m := b.d
		if m.Name == "clone" && c.selfClone(from) && c.resolve(b.scope, m.Result) == to {
			continue // what is inside can be cloned, so its clone can be a to
		}
		if why := c.hasMethod(from, m, b.scope); why != "" {
			return why
		}
		mut := m.Recv != nil && m.Recv.Mode == ast.ModeMut
		if c.method(from, m.Name).obj.d.Recv.Mode == ast.ModeMut && !mut {
			return "its method " + m.Name + " changes the receiver, but the interface asks for one that doesn't"
		}
	}
	return ""
}

// selfClone reports whether interface t asks for clone() t.
func (c *checker) selfClone(t *types.Type) bool {
	for _, b := range c.ifaces[t].all {
		if b.d.Name == "clone" && len(b.d.Params) == 0 && c.resolve(b.scope, b.d.Result) == t {
			return b.d.Recv == nil || b.d.Recv.Mode == ast.ModeBorrow
		}
	}
	return false
}

func (f *fn) mustNarrow(o *opd, from, to *types.Type) bool {
	c := f.c
	why := c.narrows(from, to)
	if c.isPrelude(to, "__Failure") && why != "" {
		d := f.errf(o.pos, "%s can't be used as an error: %s", c.ts(from), why)
		if !c.selfClone(from) {
			d.Help = "an error can be cloned, so the interface must ask for clone() " + c.ts(from)
		}
		return false
	}
	if why != "" {
		f.errf(o.pos, "%s can't be used as %s: %s", c.ts(from), c.ts(to), why).Help =
			"the value inside may still have the methods; ask with if v " + c.ts(to) + " := " + orDefault(o.name, "x") + " { .. }"
	}
	return why == ""
}

// convertIface moves an interface value into another interface.
func (f *fn) convertIface(o *opd, from, to *types.Type, what string) hir.Expr {
	c := f.c
	if !f.mustNarrow(o, from, to) {
		return c.badOpd(o.pos).x
	}
	x := f.use(o, from, what)
	if x.Type() == c.bad {
		return x
	}
	return f.callHIR(o.pos, c.convOwned(from, to), x)
}

// lendConverted borrows a place of one interface type as another interface.
func (f *fn) lendConverted(o *opd, to *types.Type) hir.Expr {
	c, pos := f.c, o.pos
	if !f.mustNarrow(o, o.t, to) {
		return c.badOpd(pos).x
	}
	from, rt := o.t, c.U.Ref(to)
	return f.blockExpr(pos, func() *opd {
		x := f.borrow(o, false)
		r := f.hidden("i", val(x, x.Type(), pos))
		vt := f.callHIR(pos, c.convTable(from, to), f.take(r, ""))
		return val(&hir.Intrinsic{T: ht(rt, pos), Op: hir.IfaceRecast, Args: []hir.Expr{f.take(r, ""), vt}}, rt, pos)
	}).x
}
