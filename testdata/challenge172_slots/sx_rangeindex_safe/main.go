// sx_rangeindex_safe: range by index reads each slot from the container after
// its own put.
package main

import "fmt"

type row struct {
	col [3][]byte
}

func (r *row) Put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	r.col[i] = d
}

func main() {
	r := &row{}
	for round := 0; round < 2; round++ {
		for i := range r.col {
			r.Put(i, []byte{byte('a' + i), byte('0' + round)})
			fmt.Print(string(r.col[i]), " ")
		}
	}
	fmt.Println(string(r.col[0]))
}
