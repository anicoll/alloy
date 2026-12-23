// calls_mapkey_struct_retain: the address is inside a struct used as an
// interface map key.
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

type place struct {
	at *byte
	id int
}

var index = map[any]bool{}

func note(b []byte) { index[place{&b[0], 1}] = true }

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		note(b)
		total += tally(b)
	}
	return total
}

func main() {
	fmt.Println(run([]int{40, 33, 48, 40}))
	sum := 0
	for k := range index {
		sum += int(*k.(place).at)
	}
	fmt.Println(len(index), sum)
}
