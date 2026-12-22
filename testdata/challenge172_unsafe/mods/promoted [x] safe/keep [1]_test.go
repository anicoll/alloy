package main

import "testing"

var first []byte

// take hides base.take in this build, so the same call in run comes here.
func (m *meter) take(p []byte) {
	m.base.take(p)
	if first == nil {
		first = append(first, p[:3]...)
	}
}

func TestKeep(t *testing.T) {
	run(&meter{}, []int{48, 40, 33, 48})
	if got := string(first[:3]); got != "aaa" {
		t.Fatalf("got %s, want aaa", got)
	}
}
