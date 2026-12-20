package main

import "fmt"

func classify(n int) (nils int) {
	for r := 0; r < 2; r++ {
		x := make([]byte, n)
		y := make([]byte, n)
		for i := range x {
			x[i], y[i] = 1, 2
		}
		if x == nil {
			nils++
		}
		if y == nil {
			nils += 10
		}
	}
	return
}

func main() { fmt.Println(classify(0)) }
