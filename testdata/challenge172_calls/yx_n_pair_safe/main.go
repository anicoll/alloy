// yx_n_pair_safe: two buffers of one round go to one callee that only reads, the first of them twice.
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
		total += sum(a)
		total += 2 * sum(b)
		total += 3 * sum(a)
	}
	return total
}

func main() { fmt.Println(run([]int{5, 3, 6, 4})) }
