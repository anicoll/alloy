package grow_test

import (
	"testing"

	grow "example.com/nx/nx_g_external_test"
)

type keeper struct{ all [][]byte }

func (k *keeper) Put(b []byte) { k.all = append(k.all, b) }

func TestKeep(t *testing.T) {
	k := &keeper{}
	grow.Each([]string{"abcdefgh", "ijk", "l"}, k)
	for i, want := range []string{"abcdefgh.", "ijk.", "l."} {
		if got := string(k.all[i]); got != want {
			t.Errorf("row %d: got %s, want %s", i, got, want)
		}
	}
}
