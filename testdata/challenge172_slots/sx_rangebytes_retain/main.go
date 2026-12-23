// sx_rangebytes_retain: range evaluates its operand once, so it keeps
// iterating over the old value after the body has put.
package main

import "fmt"

var lines [1][]byte

func put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	lines[i] = d
}

func main() {
	put(0, []byte("abcde"))
	sum := 0
	for i, b := range lines[0] {
		if i == 1 {
			put(0, []byte("ZZZZZ"))
		}
		sum = sum*2 + int(b)
	}
	fmt.Println(sum, string(lines[0]))
}
