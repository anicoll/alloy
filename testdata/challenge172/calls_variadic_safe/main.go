// calls_variadic_safe: as calls_variadic_retain, but the callee keeps a copy of its
// last argument.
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

var kept string

func last(bs ...[]byte) int {
	if kept == "" {
		kept = string(bs[len(bs)-1])
	}
	return len(bs)
}

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		total += last(b, b)
	}
	return total
}

func main() {
	fmt.Println(run([]int{40, 33, 48, 40}))
	fmt.Println(kept)
}
