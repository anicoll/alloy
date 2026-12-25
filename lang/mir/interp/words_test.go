package interp

import (
	"testing"

	"github.com/anicoll/alloy/lang/types"
)

// Storing a word into bytes writes each byte, lowest first, and only inside the
// block. A block on the heap is never read past its elements this way.
func TestSplitWord(t *testing.T) {
	b := types.NewUniverse().Basic(types.Uint8)
	for _, c := range []struct {
		name string
		room int64
		at   int64
		heap bool
		ok   bool
	}{
		{"fits", 8, 0, false, true},
		{"fits further on", 12, 4, false, true},
		{"runs over", 8, 1, false, false},
		{"block too small", 7, 0, false, false},
		{"source on the heap", 8, 0, true, false},
	} {
		m := &machine{heap: map[*life]string{}}
		dst := m.alloc(c.room, b, "bytes")
		src := pointer{cells: []*cell{{int64(0x0807060504030201)}}, life: &life{}}
		if c.heap {
			src = m.alloc(1, b, "word")
			src.cells[0].v = int64(0x0807060504030201)
		}
		err := m.guard(func() { m.copyCells(m.elemAt(dst, c.at), src, 8, b) })
		if (err == nil) != c.ok {
			t.Errorf("%s: %v", c.name, err)
		}
		for i := range int64(8) {
			if c.ok && m.elem(m.elemAt(dst, c.at), i).v != i+1 {
				t.Errorf("%s: byte %d is %v", c.name, i, m.elem(m.elemAt(dst, c.at), i).v)
			}
		}
	}
}
