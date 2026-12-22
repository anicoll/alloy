package main

import "fmt"

func get() []int { return []int{1, 2} }

func main() {
	i := 0
	goto L
L:
	for _, v := range get() {
		fmt.Println(v)
		break L
	}
	_ = i
}
