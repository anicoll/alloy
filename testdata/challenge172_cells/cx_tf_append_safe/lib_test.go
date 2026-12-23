package lib

import "testing"

func append(dst []byte, src ...byte) []byte {
	s := make([]byte, 0, len(dst)+len(src))
	for _, x := range dst {
		s = s[:len(s)+1]
		s[len(s)-1] = x
	}
	for _, x := range src {
		s = s[:len(s)+1]
		s[len(s)-1] = x
	}
	return s
}

func TestRun(t *testing.T) {
	got := run([]int{12, 9, 12, 12})
	if got != 1034501540 {
		t.Fatalf("got %d, want %d", got, 1034501540)
	}
}
