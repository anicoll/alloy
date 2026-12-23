// sx_clone_safe: append to an empty slice with no capacity copies the old
// value.
package main

import "fmt"

var blob [2][]byte

func put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	blob[i] = d
}

func main() {
	put(0, []byte("orig"))
	dup := append([]byte(nil), blob[0]...)
	put(0, []byte("edit"))
	fmt.Println(string(dup), string(blob[0]))
}
