package interp

import "github.com/anicoll/alloy/lang/types"

// The string keys of maps (std/prelude/strkey.alloy) are the one place where
// std looks at a value as bytes of another type: the 24 bytes of a string
// header hold either a header or up to 23 bytes of text and a tag. A
// rawptr[byte] or rawptr[uint64] made from a pointer to a string, or to a
// struct that begins with one, is therefore a view: pointer.str, with the
// offset into the header in pointer.off.
//
// Nothing is let through for it. Each of the 24 bytes has a value or has none,
// and reading one that has none is a violation, as is taking the text for a
// header or the other way round. When such a key is dropped, moved over or
// overwritten its bytes lose their values, so that a borrow of the old key is
// caught, and the block they are in ends their life as it does for any value.

const headerSize = 24

// inline is a string cell that holds text or raw words in place of a header.
type inline struct{ c []*cell }

func newInline() *inline {
	in := &inline{make([]*cell, headerSize)}
	for i := range in.c {
		in.c[i] = &cell{}
	}
	return in
}

// firstField is the type at offset 0 of t that is want, looking through
// structs and tuples; steps counts how many it went through.
func firstField(t *types.Type, want func(*types.Type) bool) (steps int, ok bool) {
	for t != nil && !want(t) {
		if t.Kind != types.Struct && t.Kind != types.Tuple {
			return 0, false
		}
		ts := memberTypes(t)
		if len(ts) == 0 {
			return 0, false
		}
		t = ts[0]
		steps++
	}
	return steps, t != nil
}

func isString(t *types.Type) bool { return t.Kind == types.String }

// recast is ptr_cast of p, which isn't null, between types that aren't arrays.
func (m *machine) recast(p pointer, from, to *types.Type) pointer {
	if from == nil || to == nil || from == to || p.life.dead || p.i < 0 || p.i >= len(p.cells) {
		return p // using it is what fails, if anything does
	}
	if p.str {
		if to.IsInt() {
			return p
		}
		if p.off != 0 {
			m.unsupported("cast of a pointer into a string header to %s", to)
		}
		p.str = false
		if isString(to) {
			return pointer{cells: []*cell{m.first(p)}, life: p.life}
		}
		return p
	}
	if to.Kind == types.Uint8 {
		_, p.str = firstField(from, isString)
		return p
	}
	// A pointer to a struct is a pointer to its first field.
	steps, ok := firstField(from, func(t *types.Type) bool { return t == to })
	if !ok || steps == 0 {
		return p
	}
	c := m.deref(p)
	for range steps {
		a, ok := c.v.(*agg)
		if !ok {
			return p
		}
		c = a.c[0]
	}
	return pointer{cells: []*cell{c}, life: p.life}
}

// loadKey reads size bytes at p, a view.
func (m *machine) loadKey(p pointer, size int64) int64 {
	c := m.first(p)
	m.inHeader(p, size)
	var v uint64
	for i := size - 1; i >= 0; i-- {
		at := p.off + i
		var b int64
		switch h := c.v.(type) {
		case *inline:
			x, ok := h.c[at].v.(int64)
			if !ok {
				m.fail("read of byte %d of a string key, which has no value", at)
			}
			b = x
		case header:
			switch {
			case at < 8:
				b = 0xa5 // part of an address: has a value, which means nothing
			case at < 16:
				b = h.len >> (8 * (at - 8)) & 255
			default:
				b = h.cap >> (8 * (at - 16)) & 255
			}
		default:
			m.fail("read of byte %d of a string key, which has no value", at)
		}
		v = v<<8 | uint64(b)&255
	}
	return int64(v)
}

// storeKey writes the low size bytes of x at p, a view.
func (m *machine) storeKey(p pointer, size, x int64) {
	c := m.first(p)
	m.inHeader(p, size)
	in, ok := c.v.(*inline)
	if !ok {
		in = newInline()
		c.v = in
	}
	for i := range size {
		in.c[p.off+i].v = x >> (8 * i) & 255
	}
}

func (m *machine) inHeader(p pointer, size int64) {
	if p.off < 0 || p.off+size > headerSize {
		m.fail("access outside a string key: %d bytes at %d", size, p.off)
	}
}

// text is an ordinary pointer to the byte at p, a view of a key kept inline.
func (m *machine) text(p pointer) pointer {
	in, ok := m.first(p).v.(*inline)
	if !ok {
		m.fail("borrow of the text of a string key that isn't inline")
	}
	return pointer{cells: in.c, i: int(p.off), life: p.life}
}

// put stores v in c. The fields of a struct keep their cells, as pointers to
// them stay valid; what pointed into anything else that was there finds no
// value any more.
func put(c *cell, v value) {
	if a, ok := v.(*agg); ok {
		if old, ok := c.v.(*agg); ok && len(old.c) == len(a.c) {
			for i := range a.c {
				put(old.c[i], a.c[i].v)
			}
			return
		}
	}
	if in, ok := c.v.(*inline); ok && v != value(in) {
		in.kill()
	}
	c.v = v
}

func (in *inline) kill() {
	for _, c := range in.c {
		c.v = nil
	}
}

// copyKey is mem_copy of n bytes from or to a view.
func (m *machine) copyKey(dst, src pointer, n int64) {
	at := func(p pointer, i int64) pointer { p.off += i; return p }
	b := make([]int64, n)
	for i := range n {
		if src.str {
			b[i] = m.loadKey(at(src, i), 1)
			continue
		}
		x, ok := m.elem(src, i).v.(int64)
		if !ok {
			m.fail("mem_copy from a slot with no value")
		}
		b[i] = x & 255
	}
	if !dst.str && len(dst.cells) == 1 { // the bytes of one word
		var v uint64
		for i := n - 1; i >= 0; i-- {
			v = v<<8 | uint64(b[i])
		}
		m.deref(dst).v = int64(v)
		return
	}
	for i := range n {
		if dst.str {
			m.storeKey(at(dst, i), 1, b[i])
		} else {
			m.elem(dst, i).v = b[i]
		}
	}
}
