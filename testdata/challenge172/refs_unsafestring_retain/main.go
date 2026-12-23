// refs_unsafestring_retain: a string made with unsafe.String shares the storage.
package main

import (
	"fmt"
	"unsafe"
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

func run(sizes []int) int {
	total := 0
	var head string
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		if i == 0 {
			head = unsafe.String(&b[0], 4)
		}
		total += tally(b)
	}
	return total + 100000*tally([]byte(head))
}

func main() {
	fmt.Println(run([]int{40, 33, 48, 40}))
}
