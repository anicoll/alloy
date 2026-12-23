package p

import "testing"

var seen [][]byte

// copy records what the code under test copies.
func copy(dst []byte, src string) int {
	for i := range dst {
		dst[i] = src[i]
	}
	seen = append(seen, dst)
	return len(dst)
}

func TestFill(t *testing.T) {
	Fill("abcd", 3)
	for i, b := range seen {
		if b[0] != byte(i) {
			t.Errorf("buffer %d starts with %d", i, b[0])
		}
	}
}
