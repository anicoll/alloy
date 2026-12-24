package main

import (
	"bytes"
	"fmt"
	"runtime"
	"runtime/debug"
)

func main() {
	runtime.GOMAXPROCS(1)
	debug.SetGCPercent(-1)
	buf := make([]byte, 0, 64)
	buf = append(buf, "alice"...)
	first := bytes.Clone(buf)
	buf = buf[:0]
	buf = append(buf, "bob"...)
	fmt.Println(string(first), string(buf))
}
