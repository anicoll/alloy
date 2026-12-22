package main

import "fmt"

func main() {
	b := make([]int, 4)
	d := []int{1, 2}
	c := b
	b = nil
	for _, v := range d[c[0]:] {
		fmt.Println(v)
	}
	_ = b
}
