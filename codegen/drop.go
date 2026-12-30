package codegen

import (
	"fmt"
	"strings"

	"github.com/anicoll/alloy/mir"
	"github.com/anicoll/alloy/types"
)

// Drop glue: one function per type that needs dropping.

func (e *fn) drop(p mir.Place) {
	t := e.f.PlaceType(p)
	if isVoid(t) || !t.NeedsDrop() {
		return
	}
	a := e.place(p)
	e.ins("call fastcc void %s(ptr %s)", e.g.dropGlue(t), a)
}

// glue starts a generated function; body writes it.
func (g *gen) glue(name, linkage, params string, body func(e *fn)) string {
	return g.glueAttr(name, linkage, params, "", body)
}

func (g *gen) glueAttr(name, linkage, params, extra string, body func(e *fn)) string {
	if !g.helpers[name] {
		g.helpers[name] = true
		g.queue = append(g.queue, func() {
			e := &fn{g: g, f: &mir.Func{Sym: name}, kind: map[string]blockKind{}}
			body(e)
			attr, text := g.glueDebug(e.head.String() + e.body.String() + e.cold.String())
			fmt.Fprintf(&g.out, "\ndefine internal %svoid %s(%s) #0%s%s {\nentry:\n%s}\n", linkage, name, params, extra, attr, text)
		})
	}
	return name
}

func (g *gen) dropGlue(t *types.Type) string {
	name := "@" + quote("drop."+t.String())
	return g.glue(name, "fastcc ", "ptr noundef nonnull %p", func(e *fn) {
		e.dropBody(t, "%p")
		e.ins("ret void")
	})
}

// cdrop is drop glue with the C convention (rt_drop_fn).
func (g *gen) cdrop(t *types.Type) string {
	inner := g.dropGlue(t)
	name := "@" + quote("cdrop."+t.String())
	return g.glue(name, "", "ptr %p", func(e *fn) {
		e.ins("call fastcc void %s(ptr %%p)", inner)
		e.ins("ret void")
	})
}

// envDropGlue drops the captures of a heap closure and frees them.
func (g *gen) envDropGlue(sym string, env *types.Type) string {
	name := "@" + quote("envdrop."+sym)
	return g.glue(name, "fastcc ", "ptr %p", func(e *fn) {
		e.dropAt(env, "%p")
		e.ins("call void %s(ptr %%p, i64 %d)", g.rt("rt_free"), g.size(env))
		e.ins("ret void")
	})
}

func (e *fn) dropAt(t *types.Type, p string) {
	if !isVoid(t) && t.NeedsDrop() {
		e.ins("call fastcc void %s(ptr %s)", e.g.dropGlue(t), p)
	}
}

// when emits body under a condition.
func (e *fn) when(cond string, body func()) {
	yes, no := e.label("yes"), e.label("no")
	e.ins("br i1 %s, label %%%s, label %%%s", cond, yes, no)
	e.begin(yes)
	body()
	e.ins("br label %%%s", no)
	e.begin(no)
}

// dropElems drops n values of type t starting at data.
func (e *fn) dropElems(t *types.Type, data, n string) {
	head, body, done, pre := e.label("head"), e.label("body"), e.label("done"), e.label("pre")
	e.ins("br label %%%s", pre)
	e.begin(pre)
	e.ins("br label %%%s", head)
	e.begin(head)
	i, next := e.tmp(), e.tmp()
	e.ins("%s = phi i64 [ 0, %%%s ], [ %s, %%%s ]", i, pre, next, body)
	c := e.val("icmp ult i64 %s, %s", i, n)
	e.ins("br i1 %s, label %%%s, label %%%s", c, body, done)
	e.begin(body)
	e.dropAt(t, e.elemPtr(t, data, i))
	e.ins("%s = add nuw nsw i64 %s, 1", next, i)
	e.ins("br label %%%s", head)
	e.begin(done)
}

func (e *fn) dropMembers(body string, ts []*types.Type, base string) {
	for i, m := range ts {
		if !isVoid(m) && m.NeedsDrop() {
			addr := e.gep(body, base, fieldIndex(ts, i))
			// An enum with a drop method of its own has it called for null too.
			if m.Kind == types.Enum && m.Named.DropFn == "" && e.g.layoutOf(m).niche {
				q := e.val("load ptr, ptr %s, align 8%s", addr, e.g.mark(outside))
				e.when(e.val("icmp ne ptr %s, null", q), func() {
					e.dropAt(m, addr)
				})
				continue
			}
			e.dropAt(m, addr)
		}
	}
}

func (e *fn) dropBody(t *types.Type, p string) {
	g := e.g
	if t.Named != nil && t.Named.DropFn != "" && !t.Named.Iface {
		e.ins("call fastcc void %s(ptr %s)", sym(t.Named.DropFn), p)
	}
	if t.Named != nil && t.Named.Iface {
		e.dropIface(p)
		return
	}
	free := func(data, bytes string) { e.ins("call void %s(ptr %s, i64 %s)", g.rt("rt_free"), data, bytes) }
	switch t.Kind {
	case types.String, types.List:
		if t.Kind == types.List && !isVoid(t.Elem) && t.Elem.NeedsDrop() {
			data := e.val("load ptr, ptr %s, align 8%s", p, g.mark(outside))
			e.dropElems(t.Elem, data, e.loadLen(p))
		}
		size := int64(1)
		if t.Kind == types.List {
			size = g.size(t.Elem)
		}
		c := e.loadCap(p)
		e.when(e.val("icmp ne i64 %s, 0", c), func() {
			data := e.val("load ptr, ptr %s, align 8%s", p, g.mark(outside))
			free(data, e.val("mul nuw nsw i64 %s, %d", c, size))
		})
	case types.Box:
		// A Box is never null, except inside a zeroed enum (MIR-NOTES).
		data := e.val("load ptr, ptr %s, align 8%s", p, g.mark(outside))
		e.when(e.val("icmp ne ptr %s, null", data), func() {
			e.dropAt(t.Elem, data)
			free(data, fmt.Sprint(g.size(t.Elem)))
		})
	case types.Func:
		q := e.gep(funcTy, p, 2)
		d := e.val("load ptr, ptr %s, align 8", q)
		e.when(e.val("icmp ne ptr %s, null", d), func() {
			q := e.gep(funcTy, p, 1)
			env := e.val("load ptr, ptr %s, align 8", q)
			e.ins("call fastcc void %s(ptr %s)", d, env)
		})
	case types.Array:
		if t.Elem.NeedsDrop() {
			e.dropElems(t.Elem, p, fmt.Sprint(t.Len))
		}
	case types.Struct, types.Tuple:
		e.dropMembers(g.ty(t), memberTypes(t), p)
	case types.Enum:
		l := g.layoutOf(t)
		if l.niche {
			q := e.val("load ptr, ptr %s, align 8%s", p, g.mark(outside))
			e.when(e.val("icmp ne ptr %s, null", q), func() {
				for _, m := range t.Named.Variants[l.full].Types {
					e.dropAt(m, p)
				}
			})
			return
		}
		var owners []int // the variants with something to drop
		for i, v := range t.Named.Variants {
			for _, m := range v.Types {
				if !isVoid(m) && m.NeedsDrop() {
					owners = append(owners, i)
					break
				}
			}
		}
		e.dropVariants(t, p, owners)
	}
}

// dropVariants drops what the current variant of an enum owns. With several
// candidates only a look at the tag is left to be inlined where a value dies:
// many values are of a variant that owns nothing.
func (e *fn) dropVariants(t *types.Type, p string, owners []int) {
	g := e.g
	l := g.layoutOf(t)
	load := func(e *fn, p string) string {
		return e.val("load %s, ptr %s, align %d%s", l.tag, p, l.tagSize, g.tagRange(l.tag, len(t.Named.Variants)))
	}
	drop := func(e *fn, p string, i int) {
		ts := t.Named.Variants[i].Types
		body, size, _ := g.fieldsOf(ts)
		e.dropMembers(body, ts, e.payload(l, p, size))
	}
	is := func(tag string, i int) string { return e.val("icmp eq %s %s, %d", l.tag, tag, wrapTag(l.tag, i)) }
	if len(owners) == 0 {
		return
	}
	tag := load(e, p)
	some := is(tag, owners[0])
	if len(owners) == 1 {
		e.when(some, func() { drop(e, p, owners[0]) })
		return
	}
	for _, i := range owners[1:] {
		some = e.val("or i1 %s, %s", some, is(tag, i))
	}
	owned := g.glueAttr("@"+quote("dropowned."+t.String()), "fastcc ", "ptr noundef nonnull %p", " noinline", func(e *fn) {
		tag := load(e, "%p")
		done := e.label("done")
		var labels []string
		var cases strings.Builder
		for _, i := range owners {
			labels = append(labels, e.label("own"))
			fmt.Fprintf(&cases, " %s %d, label %%%s", l.tag, wrapTag(l.tag, i), labels[len(labels)-1])
		}
		e.ins("switch %s %s, label %%%s [%s ]", l.tag, tag, done, cases.String())
		for k, i := range owners {
			e.begin(labels[k])
			drop(e, "%p", i)
			e.ins("br label %%%s", done)
		}
		e.begin(done)
		e.ins("ret void")
	})
	e.when(some, func() { e.ins("call fastcc void %s(ptr %s)", owned, p) })
}

// mainWrapper is alloy_main: call main, report an Err.
func (g *gen) mainWrapper() {
	m := g.p.Main
	res := m.Locals[0].Type
	e := &fn{g: g, f: &mir.Func{Sym: "alloy_main"}}
	code := "0"
	switch {
	case isVoid(res):
		e.ins("call fastcc void %s()", sym(m.Sym))
	case res.Kind == types.Enum && len(res.Named.Variants) == 2:
		slot := e.slot(res)
		if g.sret(res) {
			e.ins("call fastcc void %s(ptr sret(%s) %s)", sym(m.Sym), g.ty(res), slot)
		} else {
			e.store(e.val("call fastcc %s %s()", g.regTy(res), sym(m.Sym)), slot, res)
		}
		l := g.layoutOf(res)
		var bad string
		if l.niche {
			bad = e.val("icmp ne ptr %s, null", e.val("load ptr, ptr %s, align 8", slot))
		} else {
			bad = e.val("icmp ne %s %s, 0", l.tag, e.val("load %s, ptr %s, align %d", l.tag, slot, l.tagSize))
		}
		errBlock, ok := e.label("err"), e.label("ok")
		e.ins("br i1 %s, label %%%s, label %%%s", bad, errBlock, ok)
		e.begin(errBlock)
		e.ins("call void %s()", g.rt("rt_out_flush"))
		write := func(p, n string) { e.ins("%s = call i64 %s(i32 2, ptr %s, i64 %s)", e.tmp(), g.rt("rt_write"), p, n) }
		write(g.str("error: "), "7")
		ts := res.Named.Variants[1].Types
		if len(ts) == 1 {
			body, _, _ := g.fieldsOf(ts)
			pay := slot
			if !l.niche {
				pay = e.gep(body, e.gep(l.ll, slot, 1), 0)
			}
			if s := e.findString(ts[0], pay); s != "" {
				data := e.val("load ptr, ptr %s, align 8", s)
				write(data, e.loadLen(s))
			}
		}
		write(g.str("\n"), "1")
		e.ins("ret i32 1")
		e.begin(ok)
	default:
		g.errorf("main must return nothing or Result[void]")
	}
	e.ins("ret i32 %s", code)
	fmt.Fprintf(&g.out, "\ndefine i32 @alloy_main() #0 {\nentry:\n%s%s}\n", e.head.String(), e.body.String())
}

// findString is the address of the first string inside a value.
func (e *fn) findString(t *types.Type, p string) string {
	switch t.Kind {
	case types.String:
		return p
	case types.Box:
		return e.findString(t.Elem, e.loadPtr(p, t))
	case types.Struct, types.Tuple:
		ts := memberTypes(t)
		for i, m := range ts {
			switch m.Kind {
			case types.String, types.Struct, types.Tuple, types.Box:
				if s := e.findString(m, e.gep(e.g.ty(t), p, fieldIndex(ts, i))); s != "" {
					return s
				}
			}
		}
	}
	return ""
}
