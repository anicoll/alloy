// gx_region_sink_retain: a type argument keeps the pair; another generic function supplies it.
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

type sink interface{ put(a, c []byte) }

type sum struct{ n int }

func (s *sum) put(a, c []byte) { s.n = s.n*3 + tally(a) - tally(c) }

func feed[S sink](s S, sizes []int) {
	for i, n := range sizes {
		a := make([]byte, n)
		c := make([]byte, n)
		fill(a, byte('a'+i))
		fill(c, byte('n'+i))
		s.put(a, c)
	}
}

type pairs struct{ all [][2][]byte }

func (p *pairs) put(a, c []byte) { p.all = append(p.all, [2][]byte{a, c}) }

func drive[S sink](s S) func([]int) {
	return func(sizes []int) { feed(s, sizes) }
}

func main() {
	sizes := []int{6, 4, 5}
	s := &sum{}
	feed(s, sizes)
	fmt.Println(s.n)
	p := &pairs{}
	drive(p)(sizes)
	for _, x := range p.all {
		fmt.Println(string(x[0]), string(x[1]))
	}
}
