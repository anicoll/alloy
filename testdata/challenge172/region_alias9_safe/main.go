// region_alias9_safe: as region_alias9_retain, but the ninth alias is copied.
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

var kept string

// clip drops the last byte, so every call result is a different header on the
// same storage.
func clip(b []byte) []byte { return b[:len(b)-1] }

func follow(b []byte) int {
	a1 := clip(b)
	a2 := clip(a1)
	a3 := clip(a2)
	a4 := clip(a3)
	a5 := clip(a4)
	a6 := clip(a5)
	a7 := clip(a6)
	a8 := clip(a7)
	a9 := clip(a8)
	if kept == "" {
		kept = string(a9)
	}
	return tally(a9)
}

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+2)
		fill(a, byte('a'+i))
		fill(b, byte('n'+i))
		total += tally(a) + follow(b)
	}
	fmt.Println(kept)
	return total
}

func main() {
	fmt.Println(run([]int{16, 16, 16, 16}))
}
