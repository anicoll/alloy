// gx_slots_tablelend_retain: a generic method lends the caller's slice to a package array, called by interface.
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

var tableTablelend [4][]byte

func put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	tableTablelend[i] = d
}

func sum(i int) int { return tally(tableTablelend[i]) }

type lend[T text] struct{}

func (lend[T]) To(i int, v T) { tableTablelend[i] = []byte(v) }

type giver interface{ To(i int, v raw) }

func main() {
	lend[string]{}.To(1, "a string")
	mine := raw("first value")
	var g giver = lend[raw]{}
	g.To(0, mine)
	put(0, []byte("second"))
	fmt.Println(string(mine), sum(0), sum(1))
}
