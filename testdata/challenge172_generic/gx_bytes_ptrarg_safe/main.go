// gx_bytes_ptrarg_safe: pointer and value type arguments, neither keeps the buffer.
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

type taker interface{ take(b []byte) }

type byValue struct{ sum *int }

func (v byValue) take(b []byte) { *v.sum += tally(b) }

type byPointer struct{ sum int }

func (p *byPointer) take(b []byte) { p.sum = p.sum*3 + tally(b) }

func feed[S taker](s S, sizes []int) {
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		s.take(b)
	}
}

func main() {
	sizes := []int{6, 4, 5}
	total := 0
	feed(byValue{&total}, sizes)
	p := &byPointer{}
	feed(p, sizes)
	fmt.Println(total, p.sum)
}
