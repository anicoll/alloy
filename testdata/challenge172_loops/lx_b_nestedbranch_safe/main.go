// lx_b_nestedbranch_safe: two exits by continue and one normal end, with an
// int64 length and a callee that only reads.
package main

import "fmt"

func sum(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

func scan(sizes []int64) int {
	t := 0
	for i, n := range sizes {
		if n == 0 {
			continue
		}
		b := make([]byte, n)
		if sum(b) != 0 {
			t += 1 << 20
		}
		b[n-1] = byte(i)
		if i%2 == 1 {
			t += sum(b)
			continue
		}
		b[0] = 9
		t += 100 * sum(b)
	}
	return t
}

func main() { fmt.Println(scan([]int64{5, 0, 9, 3, 7})) }
