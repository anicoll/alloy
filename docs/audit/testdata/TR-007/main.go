package main

import (
	"fmt"
	"io"
)

// recorder violates the io.Writer contract by retaining p.
type recorder struct{ got [][]byte }

func (r *recorder) Write(p []byte) (int, error) { r.got = append(r.got, p); return len(p), nil }

func emit(w io.Writer, msgs []string) {
	for _, m := range msgs {
		buf := make([]byte, len(m))
		copy(buf, m)
		w.Write(buf)
	}
}

func main() {
	r := &recorder{}
	emit(r, []string{"aa", "bb", "cc"})
	for _, g := range r.got {
		fmt.Println(string(g))
	}
}
