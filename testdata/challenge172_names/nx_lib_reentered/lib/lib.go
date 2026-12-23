// nx_lib_reentered: the unseen callback calls the same function again while the outer buffer is live; each call needs its own storage.
// Analysed: ./nx_lib_reentered/lib. Run: ./nx_lib_reentered/app.
// Package lib walks sizes.
package lib

// Each calls visit once per size.
func Each(sizes []int, visit func(i int)) int {
	t := 0
	for i, n := range sizes {
		buf := make([]byte, n)
		for j := range buf {
			buf[j] = byte(i + 1)
		}
		visit(i)
		for _, c := range buf {
			t = t*2 + int(c)
		}
	}
	return t
}

// Sum passes a callback that does nothing.
func Sum(sizes []int) int { return Each(sizes, func(int) {}) }
