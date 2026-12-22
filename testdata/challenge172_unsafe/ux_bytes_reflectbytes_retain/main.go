// ux_bytes_reflectbytes_retain: reflect.Value.Bytes returns the same
// storage, kept in a field read after the loop.
package main

import (
	"fmt"
	"reflect"
)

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

type page struct{ body []byte }

func run(sizes []int) int {
	total := 0
	var p page
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		if i == 0 {
			p.body = reflect.ValueOf(b).Bytes()[2:6]
		}
		total += tally(b)
	}
	return total*1000 + tally(p.body)
}

func main() {
	fmt.Println(run([]int{48, 40, 33, 48}))
}
