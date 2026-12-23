// id_invocations_retain: each invocation returns its first buffer.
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

func run(sizes []int, base byte) []byte {
	var out []byte
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, base+byte(i))
		if i == 0 {
			out = b
		}
	}
	return out
}

func main() {
	x := run([]int{5, 5, 5}, 'a')
	y := run([]int{5, 5, 5}, 'n')
	fmt.Println(string(x), string(y))
}
