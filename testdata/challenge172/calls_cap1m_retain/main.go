// calls_cap1m_retain: as calls_carried_retain with lengths on both sides of 1 MiB.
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
	var prev []byte
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		total = total*3 + tally(prev)
		prev = b
	}
	return total
}

func main() {
	fmt.Println(run([]int{1 << 20, 5, 1<<20 - 1, 1<<20 + 1, 7, 1 << 20}))
}
