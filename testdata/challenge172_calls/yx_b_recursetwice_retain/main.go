// yx_b_recursetwice_retain: the second descent of round 0 keeps the tail that its third level gets.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

var deep []byte

func descend(b []byte, depth, keepAt int) int {
	if depth == keepAt {
		deep = b
	}
	if len(b) < 2 {
		return int(b[0])
	}
	return int(b[0]) + descend(b[1:], depth+1, keepAt)
}

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+4*i))
		total += descend(b, 0, -1)
		if i == 0 {
			total += descend(b, 0, 2)
		}
	}
	return total
}

func main() {
	fmt.Println(run([]int{5, 3, 6, 4}))
	fmt.Println(string(deep))
}
