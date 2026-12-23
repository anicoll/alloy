package p_test

import (
	"testing"

	"example.com/bytestestoverridedep/p"
	"example.com/bytestestoverridedep/q"
)

// This test binary has q compiled against p with its test files.
func TestKeep(t *testing.T) {
	if q.Run(&q.Named{Meter: &p.Meter{}}, []int{8, 5, 8}); string(p.First) != "aaaaaaaa" {
		t.Errorf("got %q", p.First)
	}
}
