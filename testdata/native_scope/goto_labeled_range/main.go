package main

import "fmt"

func get() []int { return []int{1, 2} }

func main() {
	n := 0
retry:
	n++
	if n == 1 {
		goto L
	}
L:
	for _, v := range get() {
		fmt.Println(v)
		continue L
	}
	if n < 2 {
		goto retry
	}
}
