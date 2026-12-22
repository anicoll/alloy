package main

import "fmt"

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		look(b)
		total = total*3 + tally(b)
	}
	return total
}

func main() {
	fmt.Println(run([]int{48, 40, 33, 48}), seen())
}
