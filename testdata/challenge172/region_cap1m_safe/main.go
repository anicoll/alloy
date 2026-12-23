// region_cap1m_safe: as region_pair_safe, but two members together, or one
// alone, end just below, at and above 1 MiB.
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

func run(sizes [][2]int) int {
	total := 0
	for i, n := range sizes {
		a := make([]byte, n[0])
		b := make([]byte, n[1])
		total += 1000 * (tally(a) + tally(b))
		fill(a, byte('a'+i))
		fill(b, byte('n'+i))
		total = total*3 + tally(a) - tally(b)
	}
	return total
}

func main() {
	fmt.Println(run([][2]int{{700000, 348576}, {700000, 348577}, {1 << 20, 1}, {1, 1 << 20}, {1<<20 + 1, 3}, {6, 6}, {1<<20 - 1, 1}}))
}
