// refs_closure_safe: as refs_closure_retain, but the closure captures a copy.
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
			c := append([]byte(nil), b...)
			get = func() []byte { return c }
		}
	}
	return total + tally(get())
}

func main() {
	fmt.Println(run([]int{40, 33, 48, 40}))
}
