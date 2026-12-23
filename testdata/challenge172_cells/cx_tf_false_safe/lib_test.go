package lib

import "testing"

const false = 1 == 2

func TestRun(t *testing.T) {
	got := run([][]string{{"abcd", "a tail of thirty two plain bytes"}, {"efgh", "a shorter tail"}, {"ijkl", "another tail of thirty two bytes"}, {"x"}})
	if got != 887000000 {
		t.Fatalf("got %d, want %d", got, 887000000)
	}
}
