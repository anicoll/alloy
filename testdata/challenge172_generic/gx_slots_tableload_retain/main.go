// gx_slots_tableload_retain: a package array is assigned from a field of a method result.
package main

import "fmt"

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

var tableTableload [4][]byte

func put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	tableTableload[i] = d
}

func sum(i int) int { return tally(tableTableload[i]) }

type page struct {
	id    int
	parts [4][]byte
}

type shelf struct{ pages []page }

func (s *shelf) first() page { return s.pages[0] }

func main() {
	s := &shelf{pages: []page{{1, [4][]byte{[]byte("first value")}}}}
	tableTableload = s.first().parts
	put(0, []byte("second"))
	fmt.Println(string(s.pages[0].parts[0]), sum(0))
}
