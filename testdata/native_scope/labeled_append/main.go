package main

import "fmt"

func main() {
L:
	for {
		var p struct{ n []int }
		parts := p.n
		parts = append(parts, 1)
		fmt.Println(parts)
		break L
	}
}
