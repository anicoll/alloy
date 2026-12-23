package p

import "testing"

func TestSum(t *testing.T) {
	for i := 0; i < 3; i++ {
		b := make([]byte, 10+i)
		if Dirty(b)+Sum(i) != 0 { t.Fatal("dirty") }
	}
	t.Log("here")
	if Where() != 15 { t.Errorf("golden line: got %d want 15", Where()) }
}
