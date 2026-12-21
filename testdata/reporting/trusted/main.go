package main

import (
	"bytes"
	"fmt"
)

// sink is a concrete writer; a bytes.Buffer copies what it is given.
func emit(w *bytes.Buffer, msgs []string) {
	for _, m := range msgs {
		buf := make([]byte, len(m))
		copy(buf, m)
		w.Write(buf)
	}
}

func main() {
	var w bytes.Buffer
	emit(&w, []string{"aa", "bb", "cc"})
	fmt.Println(w.String())
}
