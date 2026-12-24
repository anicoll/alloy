package main

import "fmt"

func main() {
	sum := 0
	for i := 0; i < 3; i++ {
		b := make([]byte, 64)
		switch {
		case i > 0:
			b[0] = byte(i)
		default:
			b[0] = 1
		}
		sum += int(b[0])
	}
	fmt.Println(sum)
}
