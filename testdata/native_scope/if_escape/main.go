package main

import "fmt"

func main() {
	var out []int
	if true {
		b := make([]int, 3)
		out = b
	}
	fmt.Println(out[0])
}
