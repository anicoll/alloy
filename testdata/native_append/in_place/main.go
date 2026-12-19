package main

import "fmt"

func sum(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

// The append fits in the capacity, so the generation is kept. Retiring the
// old header's storage would retire the storage that is still in use.
func main() {
	s := make([]byte, 1, 8)
	s = append(s, 2)
	fmt.Println(sum(s))
}
