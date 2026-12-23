// lx_b_negativelength_safe: a negative length panics in round 2 with the
// runtime's own message before any storage is touched.
package main

import "fmt"

func sum(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

func run(sizes []int) (t int, msg string) {
	defer func() { msg = fmt.Sprint(recover()) }()
	for _, n := range sizes {
		b := make([]byte, n)
		t += len(b) + sum(b)
	}
	return
}

func main() { fmt.Println(run([]int{4, 6, -3, 8})) }
