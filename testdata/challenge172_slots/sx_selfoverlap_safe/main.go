// sx_selfoverlap_safe: the source overlaps the old value; copy handles
// overlap, but clearing the storage first would lose it.
package main

import "fmt"

type input struct {
	pending [1][]byte
}

func (in *input) Keep(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	in.pending[i] = d
}

func (in *input) Consume(n int) { in.Keep(0, in.pending[0][n:]) }

func main() {
	in := &input{}
	in.Keep(0, []byte("GET /index"))
	for i := 0; i < 3; i++ {
		in.Consume(3)
		fmt.Printf("%q\n", in.pending[0])
	}
}
