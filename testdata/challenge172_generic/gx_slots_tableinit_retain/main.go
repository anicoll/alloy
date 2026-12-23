// gx_slots_tableinit_retain: a package array is initialised by a literal that holds another package slice.
package main

import "fmt"

var motd = []byte("first value")

var tableTableinit = [4][]byte{2: motd}

func put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	tableTableinit[i] = d
}

func main() {
	put(2, []byte("second"))
	fmt.Println(string(motd), string(tableTableinit[2]))
}
