// yx_r_twice_safe: both members go to one callee that only reads.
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
		a := make([]byte, n)
		b := make([]byte, n+2)
		fill(a, byte('a'+4*i))
		fill(b, byte('A'+4*i))
		x := sum(a)
		y := sum(b)
		z := sum(a)
		total += x + 2*y + 3*z
	}
	return total
}

func main() { fmt.Println(run([]int{5, 3, 6, 4})) }
