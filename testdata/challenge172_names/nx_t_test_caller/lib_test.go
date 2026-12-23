package recs

import "testing"

type keeper struct{ all []*Rec }

func (k *keeper) See(r *Rec) { k.all = append(k.all, r) }

func TestKeep(t *testing.T) {
	k := &keeper{}
	Each(3, k)
	for i, r := range k.all {
		if r.N != i+1 {
			t.Errorf("record %d: got %d", i, r.N)
		}
	}
}
