package main

import "os"

func use(b []byte) int { return int(b[0]) }

func f() int {
	b := make([]byte, 8)
	b[0] = 1
	x := b
	b = nil // the logical release
	return use(x)
}

func main() {
	os.Exit(f() - 1) // exits 0 through os.Exit
}
