// Package kinds holds one allocation of each dependency-transformation class.
package kinds

import "io"

// Fresh returns an allocation that its caller can use and reclaim.
func Fresh(n int) []byte { return make([]byte, n) }

// Temp allocates a scratch buffer used only inside this function.
func Temp(n int) int {
	tmp := make([]int, n)
	for i := range tmp {
		tmp[i] = i
	}
	return len(tmp)
}

var last []byte

// Remember retains its own allocation in a package-level variable.
func Remember(n int) { last = make([]byte, n) }

// Emit passes a fresh buffer to a writer whose implementation is unknown.
func Emit(w io.Writer, n int) { w.Write(make([]byte, n)) }

// Grow appends to a slice that may be reallocated.
func Grow(n int) []int {
	var s []int
	for i := 0; i < n; i++ {
		s = append(s, i)
	}
	return s
}
