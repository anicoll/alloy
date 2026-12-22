// refs_field_safe: as refs_field_retain, but the field holds a copy.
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

type holder struct{ buf []byte }

func run(sizes []int) int {
	total := 0
	var h holder
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		if i == 0 {
			h.buf = append([]byte(nil), b...)
		}
	}
	return total + tally(h.buf)
}

func main() {
	fmt.Println(run([]int{40, 33, 48, 40}))
}
