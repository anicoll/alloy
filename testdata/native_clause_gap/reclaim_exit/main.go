package main

import "fmt"

func main() {
	sum := 0
	for i := 0; i < 3; i++ {
		switch {
		default:
			b := make([]byte, 64)
			b[0] = byte(i)
			if i == 1 {
				break
			}
			sum += int(b[0])
		}
	}
	fmt.Println(sum)
}
