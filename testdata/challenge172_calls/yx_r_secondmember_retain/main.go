// yx_r_secondmember_retain: two buffers of a round go to one callee and only the second is kept.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

var kept [][]byte

func use(b []byte, keep bool) int {
	if keep {
		kept = append(kept, b)
	}
	return int(b[0]) + len(b)
}

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+1)
		fill(a, byte('a'+4*i))
		fill(b, byte('A'+4*i))
		total += use(a, false)
		total += use(b, i > 1)
	}
	return total
}

func main() {
	fmt.Println(run([]int{5, 3, 6, 4}))
	for _, k := range kept {
		fmt.Println(string(k))
	}
}
