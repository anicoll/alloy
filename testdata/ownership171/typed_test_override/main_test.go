package main

import "testing"

var first *rec

func (m *meter) take(r *rec) {
	if m.base.take(r); first == nil {
		first = r
	}
}

func TestKeep(t *testing.T) {
	if run(&meter{}, []string{"a", "bb", "ccc"}); first.name != "a" {
		t.Errorf("got %q", first.name)
	}
}
