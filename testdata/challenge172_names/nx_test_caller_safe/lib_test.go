package keep

import "testing"

type keeper struct{ all []string }

func (k *keeper) Put(b []byte) { k.all = append(k.all, string(b)) }

func TestKeep(t *testing.T) {
	k := &keeper{}
	Each([]int{3, 3, 2}, k)
	for i, want := range []string{"aaa", "bbb", "cc"} {
		if got := k.all[i]; got != want {
			t.Errorf("row %d: got %q, want %q", i, got, want)
		}
	}
}
