package pair_test

import (
	"testing"

	pair "example.com/nx/nx_r_external_test"
)

type keeper struct{ all [][]byte }

func (k *keeper) Pair(a, b []byte) { k.all = append(k.all, a) }

func TestKeep(t *testing.T) {
	k := &keeper{}
	pair.Each([]int{3, 3, 2}, k)
	for i, want := range []string{"aaa", "bbb", "cc"} {
		if got := string(k.all[i]); got != want {
			t.Errorf("row %d: got %s, want %s", i, got, want)
		}
	}
}
