package main

import (
	"bytes"
	"io"
	"strings"

	ok "example.com/processor_ok"
)

// viaFile: the application allocates and hands the buffer to a dependency
// that is outside the analysis scope.
func viaFile(n int) int {
	data := make([]byte, n)
	return ok.Consume(data)
}

// viaBuiltin: stdlib callees covered by the audited tables and the io contract.
func viaBuiltin(n int) bool {
	buf := make([]byte, n)
	r := strings.NewReader("abcdefgh")
	io.ReadFull(r, buf)
	return bytes.Equal(buf, []byte("abcdefgh")[:n])
}

func main() { println(viaFile(4), viaBuiltin(4)) }
