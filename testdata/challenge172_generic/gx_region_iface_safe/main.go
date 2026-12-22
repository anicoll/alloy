// gx_region_iface_safe: a generic pair loop behind an interface, all instances integer results.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v
	}
}

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

type number interface{ ~int | ~float64 }

type acc[N number] struct{ total N }

func (x *acc[N]) Run(sizes []int) {
	for i, n := range sizes {
		a := make([]byte, n)
		c := make([]byte, n)
		x.total += N(1000 * tally(c))
		fill(a, byte('a'+i))
		copy(c, a)
		x.total = x.total*3 + N(tally(a)-len(c))
	}
}

type runner interface{ Run(sizes []int) }

func main() {
	sizes := []int{6, 4, 5}
	f := &acc[float64]{}
	n := &acc[int]{}
	for _, r := range []runner{f, n} {
		r.Run(sizes)
	}
	fmt.Println(int(f.total), n.total)
}
