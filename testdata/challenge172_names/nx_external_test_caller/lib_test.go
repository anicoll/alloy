package keep_test

import (
	"testing"

	keep "example.com/nx/nx_external_test_caller"
)

type keeper struct{ all [][]byte }

func (k *keeper) Put(b []byte) { k.all = append(k.all, b) }

func TestKeep(t *testing.T) {
	k := &keeper{}
	keep.Each([]int{3, 3, 2}, k)
	for i, want := range []string{"aaa", "bbb", "cc"} {
		if got := string(k.all[i]); got != want {
			t.Errorf("row %d: got %q, want %q", i, got, want)
		}
	}
}
