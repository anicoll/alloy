package main

import "fmt"

func main() {
	var out []int
	switch {
	default:
		b := make([]int, 3)
		out = b
	}
	fmt.Println(out[0])
}
