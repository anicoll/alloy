package main

import "testing"

var first []byte

func (m *inner) take(p []byte) {
	if m.base.take(p); first == nil {
		first = p
	}
}

func TestKeep(t *testing.T) {
	if run(newMeter(), []int{8, 5, 8}); string(first) != "aaaaaaaa" {
		t.Errorf("got %q", first)
	}
}
