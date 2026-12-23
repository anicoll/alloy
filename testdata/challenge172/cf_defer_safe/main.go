// cf_defer_safe: a deferred call prints a value computed in the iteration.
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

func show(t int) { fmt.Println(t) }

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		defer show(tally(b))
	}
	return total
}

func main() {
	fmt.Println(run([]int{40, 33, 38, 40}))
}
