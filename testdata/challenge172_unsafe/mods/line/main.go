package main

import "fmt"

var held []byte

func main() {
	sizes := []int{48, 40, 33, 48}
	fmt.Println(one(sizes), two(sizes))
	fmt.Println(tally(held))
}
