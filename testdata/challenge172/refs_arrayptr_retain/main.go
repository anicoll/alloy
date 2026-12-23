// refs_arrayptr_retain: the head of the buffer is converted to an array pointer.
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
	var head *[4]byte
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		if i == 0 {
			head = (*[4]byte)(b)
		}
		total += tally(b)
	}
	return total + 100000*tally(head[:])
}

func main() {
	fmt.Println(run([]int{40, 33, 48, 40}))
}
