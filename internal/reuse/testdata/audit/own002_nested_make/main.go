package main

import "fmt"

var kept [][]byte

func main() {
	for i := 0; i < 3; i++ {
		buf := make([]byte, len(make([]byte, 4)))
		buf[0] = byte(i + 1)
		kept = append(kept, buf)
	}
	fmt.Println(kept)
}
