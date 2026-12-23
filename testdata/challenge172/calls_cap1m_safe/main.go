// calls_cap1m_safe: as calls_direct_safe with lengths on both sides of 1 MiB. The
// buffer is read before it is written, so stale bytes show.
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

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		total += 1000 * tally(b)
		fill(b, byte('a'+i))
		total += tally(b)
	}
	return total
}

func main() {
	fmt.Println(run([]int{1 << 20, 5, 1<<20 - 1, 1<<20 + 1, 7, 1 << 20}))
}
