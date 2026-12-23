// ux_bytes_len_arraycalls_safe: len of an array literal is not a constant
// when an element is a call: the calls run once each round and the length
// is 45.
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

var calls int

func mark(n int) int { calls += n; return calls }

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, len([45]int{mark(n), mark(1)}))
		total = total*7 + len(b) + cap(b) + 1000*tally(b)
		fill(b, byte('a'+i))
		total += tally(b) & 0xfff
	}
	return total + calls
}

func main() {
	fmt.Println(run([]int{3, 4, 5}))
}
