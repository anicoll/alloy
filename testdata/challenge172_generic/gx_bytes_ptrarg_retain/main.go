// gx_bytes_ptrarg_retain: the same method keeps the buffer for a pointer type argument and loses it for a value one.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v
	}
}

type cell struct {
	last  []byte
	trail string
}

func (c cell) with(b []byte) cell { c.last = b; return c }

type taker interface{ take(b []byte) }

type byValue struct{ c cell }

func (v byValue) take(b []byte) { v.c = v.c.with(b) }

type byPointer struct{ first []byte }

func (p *byPointer) take(b []byte) {
	if p.first == nil {
		p.first = b
	}
}

func feed[S taker](s S, sizes []int) {
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		s.take(b)
	}
}

type feeder func(sizes []int)

func bind[S taker](s S) feeder { return func(sizes []int) { feed(s, sizes) } }

func main() {
	sizes := []int{6, 4, 5}
	v := byValue{}
	feed(v, sizes)
	fmt.Println(len(v.c.last))
	p := &byPointer{}
	bind(p)(sizes)
	fmt.Println(string(p.first))
}
