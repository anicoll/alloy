package main

import "fmt"

var kept [][]byte

func main() {
	for i := 0; i < 3; i++ {
		a, b := make([]byte, 4), make([]byte, 4)
		a[0], b[0] = byte(i), byte(i+10)
		kept = append(kept, b) // b escapes; a does not
		_ = a
	}
	fmt.Println(kept)
}
