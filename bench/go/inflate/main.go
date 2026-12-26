// DEFLATE decompression of 4 MB of text, compressed at level 6.
package main

import (
	"bytes"
	"compress/flate"
	"fmt"
	"io"
)

// Log-like text, the same in every language's version.
func text(size int) []byte {
	words := [32]string{"the", "request", "of", "served", "and", "a", "connection", "to", "in", "error", "user", "is", "value", "not", "file", "time", "with", "status", "for", "found", "cache", "on", "retry", "from", "server", "response", "bytes", "by", "path", "index", "new", "closed"}
	out := make([]byte, 0, size+64)
	x := uint32(1)
	for len(out) < size {
		x = x*1103515245 + 12345
		a, b := (x>>16)%32, (x>>8)%32
		out = append(out, words[a*b/32]...)
		if x>>27 < 6 {
			n := (x >> 5) % 100000
			out = append(out, '=')
			for ; n > 0; n /= 10 {
				out = append(out, byte('0'+n%10))
			}
		}
		if x>>28 == 15 {
			out = append(out, '\n')
		} else {
			out = append(out, ' ')
		}
	}
	return out[:size]
}

func main() {
	data := text(1 << 22)
	var small bytes.Buffer
	w, _ := flate.NewWriter(&small, 6)
	w.Write(data)
	w.Close()
	back := make([]byte, len(data))
	ok := true
	for range 100 {
		_, err := io.ReadFull(flate.NewReader(bytes.NewReader(small.Bytes())), back)
		ok = ok && err == nil
	}
	fmt.Println(len(data), ok && bytes.Equal(back, data))
}
