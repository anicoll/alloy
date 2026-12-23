// sx_srcself_retain: the source of the copy is the old value, and it is read
// once more after the store.
package main

import "fmt"

var acc [2][]byte

func shift(i int, v []byte) int {
	d := make([]byte, len(v))
	copy(d, v)
	acc[i] = d
	n := 0
	for _, b := range v {
		n = n*10 + int(b-'0')
	}
	return n
}

func main() {
	shift(0, []byte("12345"))
	tail := acc[0][1:]
	one := shift(0, tail)
	two := shift(0, tail)
	fmt.Println(one, two, string(acc[0]))
}
