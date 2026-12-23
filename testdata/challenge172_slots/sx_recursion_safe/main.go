// sx_recursion_safe: each activation turns its value into a number before the
// deeper put.
package main

import "fmt"

var levels [1][]byte

func put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	levels[i] = d
}

func descend(n int) int {
	if n == 0 {
		return 0
	}
	mine := int(levels[0][0])
	put(0, []byte{byte(mine + n)})
	return descend(n-1)*2 + mine
}

func main() {
	put(0, []byte{10})
	n := descend(4)
	fmt.Println(n, levels[0][0])
}
