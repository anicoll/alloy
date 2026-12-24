// yx_n_twice_safe: two calls to one callee that only reads. No result is held in a variable, so the native run can follow everything.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

func sum(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+4*i))
		total += 3 * sum(b)
		total += sum(b)
	}
	return total
}

func main() { fmt.Println(run([]int{5, 3, 6, 4})) }
