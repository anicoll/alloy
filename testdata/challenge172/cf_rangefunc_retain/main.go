// cf_rangefunc_retain: the loop ranges over a function and keeps the first
// buffer.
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

// rounds is a range-over-func iterator, so the loop body is a function that
// the iterator calls.
func rounds(sizes []int) func(func(int, int) bool) {
	return func(yield func(int, int) bool) {
		for i, n := range sizes {
			if !yield(i, n) {
				return
			}
		}
	}
}

func run(sizes []int) int {
	total := 0
	var kept []byte
	for i, n := range rounds(sizes) {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		total += tally(b)
		if i == 0 {
			kept = b
		}
	}
	return total + 100000*tally(kept)
}

func main() { fmt.Println(run([]int{6, 5, 6})) }
