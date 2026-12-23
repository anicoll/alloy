// refs_opaque_retain: a standard library reader holds the first buffer.
package main

import (
	"bytes"
	"fmt"
)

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

func next(r *bytes.Reader) int {
	c, _ := r.ReadByte()
	return int(c)
}

func run(sizes []int) int {
	total := 0
	var r *bytes.Reader
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		if i == 0 {
			r = bytes.NewReader(b)
		}
	}
	return total + next(r)
}

func main() {
	fmt.Println(run([]int{40, 33, 48, 40}))
}
