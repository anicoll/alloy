// id_generic_safe: every instance of a generic loop copies the buffer.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v
	}
}

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

// each converts every buffer to T. A string conversion copies, a []byte
// conversion keeps the storage. One source site serves every instance.
func each[T ~string | ~[]byte](sizes []int) []T {
	var out []T
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		out = append(out, T(b))
	}
	return out
}

type name string

type raw []byte

func main() {
	for _, s := range each[string]([]int{4, 3, 4}) {
		fmt.Println(s)
	}
	for _, s := range each[name]([]int{4, 3, 4}) {
		fmt.Println(string(s))
	}
}
