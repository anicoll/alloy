// gx_region_alias_retain: a generic alias fixes one type argument to a byte slice.
package main

import "fmt"

type text interface{ ~string | ~[]byte }

type raw []byte

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v
	}
}

// two makes a pair of buffers per size and keeps A(a) and B(c): a string
// conversion copies, a byte slice conversion shares the storage.
type two[A, B text] struct {
	as []A
	bs []B
}

func (t *two[A, B]) Run(sizes []int) {
	for i, n := range sizes {
		a := make([]byte, n)
		c := make([]byte, n+2)
		fill(a, byte('a'+i))
		fill(c, byte('n'+i))
		t.as = append(t.as, A(a))
		t.bs = append(t.bs, B(c))
	}
}

func (t *two[A, B]) Show() {
	for i := range t.as {
		fmt.Println(string(t.as[i]), string(t.bs[i]))
	}
}

type runner interface {
	Run(sizes []int)
	Show()
}

type half[A text] = two[A, raw]

func main() {
	sizes := []int{6, 4, 5}
	s := &two[string, string]{}
	s.Run(sizes)
	s.Show()
	h := &half[string]{}
	run := h.Run
	run(sizes)
	h.Show()
}
