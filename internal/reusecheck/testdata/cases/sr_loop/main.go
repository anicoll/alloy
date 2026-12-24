package main

import (
	"fmt"
	"runtime"
	"runtime/debug"
)

func main() {
	runtime.GOMAXPROCS(1)
	debug.SetGCPercent(-1)
	buf := make([]byte, 0, 64)
	var rows [][]byte
	for _, name := range []string{"alice", "bob"} {
		buf = buf[:0] // maybe stale_reuse
		buf = append(buf, name...)
		rows = append(rows, buf)
	}
	fmt.Printf("%s\n", rows)
}
