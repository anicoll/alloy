// calls_alias9_retain: the last of 9 call-result aliases is stored in a global.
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

var kept []byte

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
	if kept == nil {
		kept = a9
	}
	return tally(a9)
}

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		total += follow(b)
	}
	return total
}

func main() {
	fmt.Println(run([]int{39, 39, 39}))
	fmt.Println(string(kept))
}
