package main

import "testing"

func (m *meter) reset() { m.last = 0 }

func (r *rec) String() string { return r.name }

func TestAll(t *testing.T) {
	const want = "1266 1266 23 2532 63 2"
	m := &meter{}
	if m.reset(); m.last != 0 || (&rec{name: "a"}).String() != "a" {
		t.Error(m.last)
	}
	if got := all(); got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}
