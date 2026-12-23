// gx_slots_tablegeneric_retain: a package array is read by a generic method whose sharing instance hides behind an interface.
package main

import "fmt"

type text interface{ ~string | ~[]byte }

type raw []byte

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

var tableTablegeneric [4][]byte

func put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	tableTablegeneric[i] = d
}

func sum(i int) int { return tally(tableTablegeneric[i]) }

type lens[T text] struct{}

func (lens[T]) At(i int) T { return T(tableTablegeneric[i]) }

type viewer interface{ At(i int) raw }

func main() {
	put(0, []byte("first value"))
	text := lens[string]{}.At(0)
	var v viewer = lens[raw]{}
	old := v.At(0)
	put(0, []byte("second"))
	fmt.Println(text, string(old), sum(0))
}
