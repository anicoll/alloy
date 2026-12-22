package main

import "fmt"

func f(n int) int {
	b := make([]int, 1)
	switch n {
	case 1:
		return 1
	default:
		panic(b[0])
	}
}

func main() { fmt.Println(f(1)) }
