// sx_iterresume_retain: the iterator keeps cur across yield, during which the
// loop body puts.
package main

import "fmt"

var pair [2][]byte

func put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	pair[i] = d
}

func twice(i int) func(func(int) bool) {
	return func(yield func(int) bool) {
		cur := pair[i]
		for _, k := range []int{0, len(cur) - 1} {
			if !yield(int(cur[k])) {
				return
			}
		}
	}
}

func main() {
	put(0, []byte("ab"))
	for n := range twice(0) {
		fmt.Println(n)
		put(0, []byte("yz"))
	}
	fmt.Println(string(pair[0]))
}
