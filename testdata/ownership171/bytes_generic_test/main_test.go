package main

import "testing"

func TestLinesAreDistinct(t *testing.T) {
	if got := lines[[]byte](3); got[0][0] != 'a' || got[2][0] != 'c' {
		t.Errorf("%q", got)
	}
}
