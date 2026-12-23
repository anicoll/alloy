package main

import "testing"

func TestSpaced(t *testing.T) {
	var prev []byte
	for i, n := range []int{48, 48, 48} {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		if i > 0 && prev[0] != b[0]-1 {
			t.Fatalf("got %c, want %c", prev[0], b[0]-1)
		}
		prev = b
	}
}
