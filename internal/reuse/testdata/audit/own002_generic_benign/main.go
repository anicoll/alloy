package main

import "fmt"

// Positive control: both instantiations of the generic loop only call code
// that provably cannot re-enter it, so the shared rewrite is still accepted.
var total int

func consume(b []byte) {
	for _, c := range b {
		total += int(c)
	}
}

func Run[T any](v T, n int) {
	for i := 0; i < n; i++ {
		buf := make([]byte, 4)
		buf[0] = byte(i + 1)
		consume(buf)
	}
}

func main() {
	Run(1, 3)
	Run("x", 3)
	fmt.Println(total)
}
