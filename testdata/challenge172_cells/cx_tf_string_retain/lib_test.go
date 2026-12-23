package lib

import "testing"

type string []byte

func TestRun(t *testing.T) {
	got := run([]int{40, 33, 40, 40})
	if got != 1507400194 {
		t.Fatalf("got %d, want %d", got, 1507400194)
	}
}
