// region_cap1m_retain: as region_member_retain, but two members together, or one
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
	var kept []byte
	for i, n := range sizes {
		a := make([]byte, n[0])
		b := make([]byte, n[1])
		fill(a, byte('a'+i))
		fill(b, byte('n'+i))
		total += tally(a)
		if i == 0 {
			kept = b
		}
	}
	fmt.Println(len(kept), tally(kept))
	return total
}

func main() {
	fmt.Println(run([][2]int{{700000, 348576}, {700000, 348577}, {1 << 20, 1}, {1, 1 << 20}, {1<<20 + 1, 3}, {6, 6}, {1<<20 - 1, 1}}))
}
