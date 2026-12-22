package main

import "fmt"

func main() {
	sum := 0
	var prev []byte
	for i := 0; i < 3; i++ {
		if i > 100 {
			fmt.Println()
		}
		switch {
		default:
			b := make([]byte, 64)
			b[0] = byte(i + 1)
			if prev != nil {
				sum += int(prev[0])
			}
			prev = b
		}
	}
	fmt.Println(sum, prev[0])
}
