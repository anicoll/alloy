// lx_b_chanstruct_retain: a struct sent on a buffered channel carries the
// buffer to a drain after the loop.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

type packet struct {
	seq  int
	body []byte
}

func produce(q chan<- packet, sizes []int) {
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('A'+7*i))
		q <- packet{i, b}
	}
	close(q)
}

func main() {
	q := make(chan packet, 8)
	produce(q, []int{3, 5, 2})
	for p := range q {
		fmt.Println(p.seq, string(p.body))
	}
}
