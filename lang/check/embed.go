package check

import (
	"fmt"

	"github.com/anicoll/alloy/lang/ast"
	"github.com/anicoll/alloy/lang/types"
)

// Embedding. The fields and methods of an embedded field are promoted by Go's
// rules: the least deep one wins, and two at the same depth are ambiguous. It
// is all resolved here: x.Name turns into x.Inner.Name, and a promoted method
// gets the embedded field as its receiver.

// promotion says where a promoted name is found.
type promotion struct {
	path  []int      // the embedded fields to go through
	field int        // the field in the last one, or -1
	hit   *methodHit // the method, if it is one
	fail  string     // why the name can't be used
}

type promoKey struct {
	t    *types.Type
	name string
}

func (c *checker) checkEmbedded(f ast.Field, t *types.Type) {
	if !f.Embedded || t == c.bad {
		return
	}
	switch in := embeddedType(t); {
	case t.Kind == types.Ref:
	case in.Kind == types.Box:
		c.errf(f.Pos, "%s can't be embedded: only a named type or *T of one", c.ts(t))
	}
}

func embeddedType(t *types.Type) *types.Type {
	if t.Kind == types.Box {
		return t.Elem
	}
	return t
}

// promoted looks name up in the embedded fields of t. It is nil if there is
// none, or if t itself has a field or method of that name.
func (c *checker) promoted(t *types.Type, name string) *promotion {
	if t.Kind != types.Struct || t.Named.Iface || name == "drop" || name == "clone" || name == "_" {
		return nil
	}
	any := false
	for _, fd := range t.Named.Fields {
		if fd.Name == name {
			return nil
		}
		any = any || fd.Embedded
	}
	if !any || c.ownMethod(t, name) != nil {
		return nil
	}
	key := promoKey{t, name}
	if p, ok := c.promos[key]; ok {
		return p
	}
	p := c.findPromoted(t, name)
	if len(c.incomplete) == 0 {
		c.promos[key] = p
	}
	return p
}

// ownMethod is a method declared for t, not one for every type.
func (c *checker) ownMethod(t *types.Type, name string) *methodHit {
	if t.Named == nil && c.base(t) == t {
		return nil
	}
	h := c.method(t, name)
	if h.obj == nil || !c.isIface(t) && specificity(h.obj.recv, h.obj.tpset()) == 0 {
		return nil
	}
	return h
}

func (c *checker) findPromoted(t *types.Type, name string) *promotion {
	type level struct {
		t    *types.Type
		path []int
		via  string
	}
	now := []level{{t: t}}
	seen := map[*types.Type]bool{t: true}
	for len(now) > 0 {
		var next []level
		var found *promotion
		var first string
		for _, l := range now {
			if l.t.Kind != types.Struct || l.t.Named.Iface {
				continue
			}
			for i, fd := range l.t.Named.Fields {
				if !fd.Embedded || fd.Type == c.bad {
					continue
				}
				n := level{embeddedType(fd.Type), append(l.path[:len(l.path):len(l.path)], i), l.via + "." + fd.Name}
				p := &promotion{path: n.path, field: -1, hit: c.ownMethod(n.t, name)}
				if n.t.Kind == types.Struct && !n.t.Named.Iface {
					for j, in := range n.t.Named.Fields {
						if in.Name == name {
							p.field = j
						}
					}
				}
				if p.hit != nil || p.field >= 0 {
					if found != nil {
						return &promotion{fail: fmt.Sprintf("%s is ambiguous: it is in %s and in %s", name, first[1:], n.via[1:])}
					}
					found, first = p, n.via
				}
				if !seen[n.t] { // else it is also less deep, and has no such name
					next = append(next, n)
				}
			}
		}
		if found != nil {
			return found
		}
		for _, n := range next {
			seen[n.t] = true
		}
		now = next
	}
	return nil
}

// anyMethod finds a method of t as an interface sees it: declared for t, or for
// what a box holds, or promoted.
func (c *checker) anyMethod(t *types.Type, name string) *methodHit {
	h := c.method(t, name)
	if h.obj == nil && h.fail == "" && t.Kind == types.Box {
		t = t.Elem
		h = c.method(t, name)
	}
	if h.obj == nil && h.fail == "" {
		if p := c.promoted(t, name); p != nil && p.fail != "" {
			return &methodHit{fail: p.fail}
		} else if p != nil && p.hit != nil {
			return p.hit
		}
	}
	return h
}

// walk goes from o to the embedded field at the end of path.
func (f *fn) walk(o *opd, path []int) *opd {
	for _, i := range path {
		if o = f.field(o, i); o.t.Kind == types.Box {
			o = f.deref(o)
		}
	}
	return o
}

func (f *fn) promotedField(o *opd, name string, pos ast.Pos) *opd {
	c := f.c
	p := c.promoted(o.t, name)
	if p == nil || p.hit != nil {
		return nil
	}
	if p.fail != "" {
		return f.bad(pos, "%s", p.fail)
	}
	in := f.walk(o, p.path)
	if !f.visible(in.t.Named.Pkg, name) {
		return f.bad(pos, "%s.%s is not exported", in.text(), name)
	}
	if in.t.Named.Fields[p.field].Type == c.bad {
		return c.badOpd(pos)
	}
	r := f.field(in, p.field)
	r.pos = pos
	return r
}

// promotedMethod finds a promoted method and its receiver. A hit without obj
// says why there is none.
func (f *fn) promotedMethod(o *opd, name string) (*methodHit, *opd) {
	p := f.c.promoted(o.t, name)
	switch {
	case p == nil || p.fail == "" && p.hit == nil:
		return nil, nil
	case p.fail != "":
		return &methodHit{fail: p.fail}, nil
	}
	return p.hit, f.walk(o, p.path)
}

// boundMethod is a method of an interface with the scope of its types.
type boundMethod struct {
	d     *ast.FuncDecl
	scope *tscope
}

type boundCon struct {
	con   ast.TypeExpr
	scope *tscope
}

// ifaceMethods lists the methods of interface o, those of the interfaces in it
// included, and the constraints like comparable that it embeds.
func (c *checker) ifaceMethods(o *typeObj, s *tscope) ([]boundMethod, []boundCon) {
	it := o.d.Type.(*ast.InterfaceType)
	var ms []boundMethod
	var cons []boundCon
	for _, m := range it.Methods {
		ms = append(ms, boundMethod{m, s})
	}
	if len(it.Embeds) == 0 {
		return ms, nil
	}
	if o.busy {
		c.errf(o.d.Pos, "interface %s embeds itself", o.d.Name)
		it.Embeds = nil // reported once
		return nil, nil
	}
	o.busy = true
	defer func() { o.busy = false }()
	for _, te := range it.Embeds {
		nt, ok := te.(*ast.NamedType)
		if !ok {
			c.errf(te.Position(), "an interface can only embed interfaces, not %s", typeString(te))
			continue
		}
		switch in := c.lookupType(s, nt, true).(type) {
		case string:
			switch in {
			case "any":
				continue
			case "comparable", "ordered", "number":
				cons = append(cons, boundCon{te, s})
				continue
			}
		case *typeObj:
			if _, ok := in.d.Type.(*ast.InterfaceType); !ok {
				break
			}
			if len(nt.Args) != len(in.d.TypeParams) {
				c.errf(te.Position(), "interface %s needs %s", nt.Name, plural(len(in.d.TypeParams), "type argument"))
				continue
			}
			is := in.scope(map[string]*types.Type{})
			for i, tp := range in.d.TypeParams {
				is.env[tp.Name] = c.resolve(s, nt.Args[i])
			}
			more, morecons := c.ifaceMethods(in, is)
			cons = append(cons, morecons...)
			for _, m := range more {
				ms = c.addMethod(ms, m, te.Position())
			}
			continue
		case nil:
			c.resolve(s, te) // reports it
			continue
		}
		c.errf(te.Position(), "an interface can only embed interfaces, not %s", typeString(te))
	}
	return ms, cons
}

// addMethod adds m to ms. The same method may come from two interfaces.
func (c *checker) addMethod(ms []boundMethod, m boundMethod, pos ast.Pos) []boundMethod {
	for i, x := range ms {
		if x.d.Name != m.d.Name {
			continue
		}
		mode := func(d *ast.FuncDecl) ast.Mode {
			if d.Recv != nil {
				return d.Recv.Mode
			}
			return ast.ModeBorrow
		}
		a := c.U.Func(c.paramTypes(x.scope, x.d.Params), c.resolve(x.scope, x.d.Result))
		b := c.U.Func(c.paramTypes(m.scope, m.d.Params), c.resolve(m.scope, m.d.Result))
		if a != b {
			c.errf(pos, "method %s is asked for twice, as %s and as %s", m.d.Name, c.ts(a), c.ts(b))
		}
		if mode(m.d) == ast.ModeMut && mode(x.d) != ast.ModeMut {
			ms[i] = m // the one that allows more
		}
		return ms
	}
	return append(ms, m)
}
