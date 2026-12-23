// gx_slots_tableiface_retain: a package array of slots is read through an interface on an empty type.
package main

import "fmt"

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

var tableTableiface [4][]byte

func put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	tableTableiface[i] = d
}

func sum(i int) int { return tally(tableTableiface[i]) }

type window struct{}

func (window) At(i int) []byte { return tableTableiface[i] }

type viewer interface{ At(i int) []byte }

func main() {
	put(0, []byte("first value"))
	fmt.Println(sum(0))
	var v viewer = window{}
	old := v.At(0)
	put(0, []byte("second"))
	fmt.Println(string(old), sum(0))
}
