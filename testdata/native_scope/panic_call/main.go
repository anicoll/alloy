package main

import "fmt"

func sum(s []int) int {
	t := 0
	for i := range s {
		t += s[i]
	}
	return t
}

func f() {
	b := make([]int, 3)
	panic(sum(b))
}

func main() {
	defer func() { fmt.Println("recovered", recover()) }()
	f()
}
