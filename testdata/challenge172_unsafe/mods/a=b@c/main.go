package main

import "fmt"

var held []byte

func main() {
	sizes := []int{48, 40, 33, 48}
	fmt.Println(spaced(sizes))
	fmt.Println(tally(held))
	fmt.Println(under(sizes), dashed(sizes), at(sizes))
	fmt.Println(tally(held))
}
