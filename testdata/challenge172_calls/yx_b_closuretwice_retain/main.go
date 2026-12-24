// yx_b_closuretwice_retain: the second call of a local function in round 2 leaves the buffer in a variable of the caller.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

func run(sizes []int) (int, []byte) {
	total := 0
	var last []byte
	see := func(p []byte, keep bool) {
		total += int(p[len(p)-1])
		if keep {
			last = p
		}
	}
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+4*i))
		see(b, false)
		see(b[1:], i == 2)
	}
	return total, last
}

func main() {
	total, last := run([]int{5, 3, 6, 4})
	fmt.Println(total, string(last))
}
