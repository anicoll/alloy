// refs_value_safe: a field stores values read from the buffer, never a reference.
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

type holder struct {
	n     int
	first byte
}

func run(sizes []int) int {
	total := 0
	var h holder
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		if i == 0 {
			h.n, h.first = len(b), b[0]
		}
		total += tally(b)
	}
	return total + h.n + int(h.first)
}

func main() {
	fmt.Println(run([]int{40, 33, 48, 40}))
}
