package main

import "testing"

var first *rec

// take hides base.take in this build, so the same call in run comes here.
func (m *meter) take(p []rec) {
	m.base.take(p)
	if first == nil {
		first = &p[2]
	}
}

func TestKeep(t *testing.T) {
	run(&meter{}, []int{5, 3, 4, 5})
	if got := first.n; got != 2 {
		t.Fatalf("got %d, want 2", got)
	}
}
