// sx_recursion_retain: every activation holds the value it found; the
// innermost one puts, and the outer ones read theirs while unwinding.
package main

import "fmt"

var levels [1][]byte

func put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	levels[i] = d
}

func descend(n int) {
	if n == 0 {
		put(0, []byte("floor"))
		return
	}
	mine := levels[0]
	descend(n - 1)
	fmt.Println(n, string(mine))
}

func main() {
	put(0, []byte("attic"))
	descend(3)
	fmt.Println(string(levels[0]))
}
