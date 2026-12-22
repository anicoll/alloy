package main

import "fmt"

func sum(s []int) int {
	t := 0
	for i := range s {
		t += s[i]
	}
	return t
}

func f(n int) int {
	switch n {
	case 1:
		b := make([]int, 3)
		b[0] = 7
		return sum(b)
	}
	return 0
}

func main() { fmt.Println(f(1)) }
