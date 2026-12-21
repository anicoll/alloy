package main

import "fmt"

func sum(b []byte) int {
	s := 0
	for _, x := range b {
		s += int(x)
	}
	return s
}

func main() {
	b := make([]byte, 64)
	b[0] = 1
	fmt.Println(sum(b))
}
