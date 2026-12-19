package dep

import (
	"example.com/dep/inner"
	"strings"
)

// Build returns a fresh allocation.
func Build(n int) []byte { return make([]byte, n) }

// Sum only reads its argument.
func Sum(b []byte) int {
	t := 0
	for _, v := range b {
		t += int(v)
	}
	return t + inner.Twice(len(strings.Repeat("x", 2)))
}
