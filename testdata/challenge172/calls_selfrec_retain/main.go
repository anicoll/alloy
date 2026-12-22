// calls_selfrec_retain: the base case of a self recursion keeps the buffer.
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

var kept []byte

// walk calls itself on a shorter view until d reaches zero.
func walk(b []byte, d int) int {
	if d == 0 {
		if kept == nil {
			kept = b
		}
		return tally(b)
	}
	return walk(b[1:], d-1) + 1
}

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		total += walk(b, 20)
	}
	return total
}

func main() {
	fmt.Println(run([]int{40, 33, 48, 40}))
	fmt.Println(string(kept))
}
