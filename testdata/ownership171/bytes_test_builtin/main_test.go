package main

import "testing"

var first []byte

func copy(dst []byte, src string) int {
	n := len(append(dst[:0], src...))
	if first == nil {
		first = dst[:n]
	}
	return n
}

func TestKeep(t *testing.T) {
	if run([]string{"aaaa", "bb", "cccc"}); string(first) != "aaaa" {
		t.Errorf("got %q", first)
	}
}
