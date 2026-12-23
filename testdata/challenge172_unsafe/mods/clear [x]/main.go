package main

import "fmt"

func run(sizes []int) int {
	stale := 0
	for i, n := range sizes {
		b := make([]byte, n)
		stale += tally(b)
		fill(b, byte('a'+i))
	}
	return stale
}

func main() {
	fmt.Println(run([]int{48, 40, 33, 48}))
}
