package main

import "fmt"

func main() {
	sizes := []int{48, 40, 33, 48}
	fmt.Println(spaced(sizes), under(sizes), equals(sizes))
}
