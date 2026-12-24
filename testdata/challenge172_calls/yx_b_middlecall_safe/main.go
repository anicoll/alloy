// yx_b_middlecall_safe: the middle call keeps a string, which is a copy.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

var tails []string

func mark(b []byte, where int) int {
	if where == 2 {
		tails = append(tails, string(b[1:3]))
	}
	return int(b[where%len(b)])
}

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+4*i))
		total += mark(b, 1) + mark(b, 2) + mark(b, 3)
	}
	return total
}

func main() {
	fmt.Println(run([]int{5, 3, 6, 4}))
	for _, t := range tails {
		fmt.Println(t)
	}
}
