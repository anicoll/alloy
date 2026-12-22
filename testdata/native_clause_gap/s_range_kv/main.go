package main

import "fmt"

func main() {
	b := make([]int, 4)
	c := b
	b = nil
	for c[0] = range 3 {
	}
	fmt.Println(b == nil)
}
