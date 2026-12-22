// Package q has no test files. Its loop calls a promoted method of p.Meter.
package q

import "example.com/bytestestoverridedep/p"

type Named struct {
	Name string
	*p.Meter
}

func Run(m *Named, sizes []int) (total int) {
	for i, n := range sizes {
		b := make([]byte, n)
		for j := range b {
			b[j] = byte('a' + i)
		}
		m.Take(b)
		total = total*3 + int(b[n-1])
	}
	return total
}
