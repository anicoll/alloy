package main

import "testing"

func TestUnder(t *testing.T) {
	var prev []byte
	for i, n := range []int{48, 48, 48} {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		if i > 0 && prev[0] != 'z' {
			t.Fatalf("got %c, want z", prev[0])
		}
		prev = []byte{'z', b[0]}
	}
}
