package main

import "fmt"

func build(n int) []byte {
	b := make([]byte, n)
	b[0] = 7
	return b
}

// The allocation is stored into a map: lifetime is governed by map
// retention/eviction, not by this function. Unknown in v1.
func main() {
	m := make(map[string][]byte)
	m["k"] = build(4)
	fmt.Println(m["k"][0])
}
