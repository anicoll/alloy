package main

import (
	"fmt"
	"io"
)

type retainingReader struct {
	n    int
	held [][]byte
}

func (r *retainingReader) Read(p []byte) (int, error) {
	if r.n >= 3 {
		return 0, io.EOF
	}
	r.n++
	for i := range p {
		p[i] = byte('a' + r.n)
	}
	r.held = append(r.held, p)
	return len(p), nil
}

func drain(src io.Reader) {
	for {
		buf := make([]byte, 4)
		n, err := src.Read(buf)
		_ = n
		if err != nil {
			return
		}
	}
}

func main() {
	rr := &retainingReader{}
	drain(rr)
	for _, h := range rr.held {
		fmt.Println(string(h))
	}
}
