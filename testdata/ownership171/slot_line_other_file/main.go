// The store in fill is not a slot store that the analysis reports. A directive
// in put.go gives an analysed store its position.
package main

import "fmt"

func fill(X *[2][]byte, i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	X[i] = d
}

func main() {
	put(0, []byte("aaaa"))
	var r [2][]byte
	fill(&r, 0, []byte("aaaa"))
	k := r[0]
	fill(&r, 0, []byte("bbbb"))
	fmt.Println(string(k), string(X[0]))
}
