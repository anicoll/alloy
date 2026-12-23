// sx_sortbytes_retain: slices.SortFunc sorts the old value in place while its
// comparison replaces the slot.
package main

import (
	"cmp"
	"fmt"
	"slices"
)

var words [2][]byte

func put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	words[i] = d
}

func main() {
	put(1, []byte("hgfedcba"))
	letters := words[1]
	done := false
	slices.SortFunc(letters, func(a, b byte) int {
		if !done {
			done = true
			put(1, []byte("zzzz"))
		}
		return cmp.Compare(a, b)
	})
	fmt.Println(string(letters), string(words[1]))
}
