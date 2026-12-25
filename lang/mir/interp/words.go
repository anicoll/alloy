package interp

// splitWord is mem_copy of the n bytes of a number to a block of bytes, the
// other direction of what copyCells does for a word that is read. The source
// must be a local: one cell of a block on the heap is one element, and copying
// more than there are is a fault. It reports whether this was such a copy.
func (m *machine) splitWord(dst, src pointer, n int64) bool {
	if n != 2 && n != 4 && n != 8 || len(src.cells) != 1 || src.i != 0 || len(dst.cells) < int(n) ||
		src.life.heap {
		return false
	}
	v, ok := m.deref(src).v.(int64)
	if !ok {
		return false
	}
	for i := range n {
		m.elem(dst, i).v = int64(uint64(v) >> (8 * i) & 255)
	}
	return true
}
