// slots_global_safe: the container is a package-level array instead of a struct
// field.
package main

import "fmt"

var slots [3][]byte

func put(i int, in []byte) {
	d := make([]byte, len(in))
	copy(d, in)
	slots[i] = d
}

func sum(i int) int {
	t := 0
	for _, b := range slots[i] {
		t += int(b)
	}
	return t
}

func main() {
	for _, s := range []string{"generation one", "two", "three!", "", "a longer generation five", "six"} {
		put(1, []byte(s))
		fmt.Println(len(slots[1]), sum(1))
	}
}
