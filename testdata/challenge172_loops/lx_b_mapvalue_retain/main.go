// lx_b_mapvalue_retain: each buffer becomes a value of a package-level map
// that is read after the loop.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

var store = map[string][]byte{}

func load(names []string, n int) {
	for i, k := range names {
		b := make([]byte, n)
		fill(b, byte('a'+5*i))
		store[k] = b
	}
}

func main() {
	names := []string{"x", "y", "z"}
	load(names, 4)
	for _, k := range names {
		fmt.Printf("%s=%s\n", k, store[k])
	}
}
