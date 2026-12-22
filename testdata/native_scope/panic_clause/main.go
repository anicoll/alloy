package main

import "fmt"

func g(x int) int {
	switch x {
	case 1:
		b := []int{1}
		panic(b[0])
	default:
		return 2
	}
}

func main() { fmt.Println(g(2)) }
