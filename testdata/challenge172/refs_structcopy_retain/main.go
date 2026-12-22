// refs_structcopy_retain: a struct holding the buffer is copied out of the
// iteration.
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
	var snap holder
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		h := holder{buf: b}
		if i == 0 {
			snap = h
		}
		total += tally(h.buf)
	}
	return total + 100000*tally(snap.buf)
}

func main() {
	fmt.Println(run([]int{40, 33, 48, 40}))
}
