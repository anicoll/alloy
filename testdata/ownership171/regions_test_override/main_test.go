package main

import (
	"bytes"
	"testing"
)

var kept [][]byte

func (m *meter) take(p []byte) {
	m.base.take(p)
	kept = append(kept, p)
}

func TestKeep(t *testing.T) {
	run(&meter{}, []int{8, 8, 8, 8})
	if got := bytes.Join(kept, nil); string(got) != "aaaaaaaabbbbbbbbccccccccdddddddd" {
		t.Errorf("got %q", got)
	}
}
