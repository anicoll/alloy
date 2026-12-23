// lx_b_derefcopy_retain: the struct that holds the buffer is copied through a
// pointer into longer-lived memory.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

type item struct {
	id   int
	body []byte
}

func assign(dst *item, src item) { *dst = src }

func main() {
	sizes := []int{5, 4, 5}
	table := make([]item, len(sizes))
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+8*i))
		tmp := item{id: i, body: b}
		assign(&table[i], tmp)
	}
	for _, it := range table {
		fmt.Println(it.id, string(it.body))
	}
}
