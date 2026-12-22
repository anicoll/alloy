// lx_b_hugelength_safe: a length no allocation can satisfy panics with the
// runtime's own message, and earlier rounds count.
package main

import "fmt"

func run(sizes []int) (t int, msg string) {
	defer func() { msg = fmt.Sprint(recover()) }()
	for _, n := range sizes {
		b := make([]byte, n)
		b[0]++
		t += int(b[0]) + len(b)
	}
	return
}

func main() { fmt.Println(run([]int{4, 6, 1 << 62, 8})) }
