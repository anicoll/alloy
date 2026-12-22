// cf_panicheld_retain: a deferred function reads the first buffer while
// recovering from a panic in a later round.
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

func run(sizes []int) {
	var held []byte
	defer func() { fmt.Println(recover(), string(held)) }()
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		if i == 0 {
			held = b
		}
		if i == 2 {
			panic("round 2")
		}
	}
}

func main() { run([]int{8, 8, 8, 8}) }
