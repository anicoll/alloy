package main

import (
	"fmt"

	"example.com/ux/dep"
)

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		for k := range b {
			b[k] = byte('a' + i)
		}
		dep.Look(b)
		total = total*3 + int(b[0]) + n
	}
	return total
}

func main() {
	fmt.Println(run([]int{48, 40, 33, 48}), dep.First())
}
