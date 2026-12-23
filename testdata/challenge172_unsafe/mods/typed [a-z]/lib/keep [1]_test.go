package lib_test

import (
	"testing"

	"example.com/ux/typedexternal/lib"
)

type keeper struct{ last *lib.Rec }

func (k *keeper) Take(items []lib.Rec) {
	if k.last == nil {
		k.last = &items[len(items)-1]
	}
}

func TestKeep(t *testing.T) {
	k := &keeper{}
	lib.Run(k, []int{4, 3, 2, 4})
	if k.last.N != 3 {
		t.Fatalf("got %d, want 3", k.last.N)
	}
}
