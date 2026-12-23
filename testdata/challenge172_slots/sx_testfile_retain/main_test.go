package main

import "testing"

func TestOldValueIsStable(t *testing.T) {
	m := &memo{}
	m.Put(0, []byte("one"))
	first := m.cells[0]
	m.Put(0, []byte("two"))
	if string(first) != "one" {
		t.Fatalf("first value became %q", first)
	}
}
