// refs_closure_retain: a stored closure returns the buffer.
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
	var get func() []byte
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		if i == 0 {
			get = func() []byte { return b }
		}
	}
	return total + tally(get())
}

func main() {
	fmt.Println(run([]int{40, 33, 48, 40}))
}
