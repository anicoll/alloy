package interp

import (
	"strings"
	"testing"

	"github.com/anicoll/alloy/lang/types"
)

// A borrow of the text of a key ends with the key: when the entry is
// overwritten or dropped and when its block is freed.
func TestKeyBorrowEnds(t *testing.T) {
	u := types.NewUniverse()
	entry := u.Tuple(u.Basic(types.String), u.Basic(types.Int64))
	for name, end := range map[string]func(m *machine, block pointer){
		"overwritten": func(m *machine, b pointer) { m.copyCells(b, m.elemAt(b, 1), 1, entry) },
		"dropped":     func(m *machine, b pointer) { wipe(m.deref(b)) },
		"freed":       func(m *machine, b pointer) { m.free(b, "entries") },
		"written":     func(m *machine, b pointer) { put(m.first(b), header{}) },
		"nothing":     func(m *machine, b pointer) {},
	} {
		m := &machine{heap: map[*life]string{}}
		b := m.alloc(2, entry, "test")
		for i := range int64(2) {
			m.storeKey(m.recast(m.elemAt(b, i), entry, u.Basic(types.Uint8)), 8, 0x6162636465666768)
		}
		text := m.text(m.recast(b, entry, u.Basic(types.Uint8)))
		err := m.guard(func() {
			end(m, b)
			if c := m.elem(text, 3); c.v == nil {
				m.fail("no value")
			} else if c.v != int64(0x65) {
				t.Errorf("%s: read %v", name, c.v)
			}
		})
		if name == "nothing" {
			if err != nil {
				t.Error(err)
			}
		} else if err == nil || !strings.Contains(err.Error(), "violation") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func (m *machine) elemAt(p pointer, i int64) pointer { p.i += int(i); return p }
