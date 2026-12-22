// calls_tuple_safe: a callee returns views in a tuple; none is kept.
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

func split(b []byte) (int, []byte, []byte) { return len(b), b[:2], b[2:] }

func run(sizes []int) int {
	total := 0
	var keep int
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		m, x, y := split(b)
		if i == 0 {
			keep = m
		}
		total += tally(x) + tally(y)
	}
	return total + keep
}

func main() {
	fmt.Println(run([]int{40, 33, 48, 40}))
}
