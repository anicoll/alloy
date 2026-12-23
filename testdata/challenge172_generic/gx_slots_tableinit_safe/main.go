// gx_slots_tableinit_safe: a package array is initialised by a call that makes fresh, distinct values.
package main

import "fmt"

func build() (t [4][]byte) {
	for i := range t {
		t[i] = []byte("first value")
	}
	return t
}

var tableTableinit = build()

func put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	tableTableinit[i] = d
}

func main() {
	put(2, []byte("second"))
	fmt.Println(string(tableTableinit[2]), string(tableTableinit[3]))
}
