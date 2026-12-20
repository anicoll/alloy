package main

import "fmt"

var kept [][]byte

func size(p []byte) int { return len(p) }

func main() {
	for i := 0; i < 3; i++ {
		b := make([]byte, size(make([]byte, 4))) // inner make is benign, outer escapes
		b[0] = byte(i + 1)
		kept = append(kept, b)
	}
	fmt.Println(kept)
}
