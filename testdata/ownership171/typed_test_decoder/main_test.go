package main

import "testing"

var first *label

func (l *label) UnmarshalJSON(p []byte) error {
	l.Text = string(p)
	if first == nil {
		first = l
	}
	return nil
}

func TestKeep(t *testing.T) {
	if run([]string{`{"Label":1}`, `{"Label":2}`}); first.Text != "1" {
		t.Errorf("got %q", first.Text)
	}
}
