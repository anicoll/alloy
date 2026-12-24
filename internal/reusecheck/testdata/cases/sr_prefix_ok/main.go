package main

import (
	"fmt"
	"runtime"
	"runtime/debug"
)

func main() {
	runtime.GOMAXPROCS(1)
	debug.SetGCPercent(-1)
	buf := append(make([]byte, 0, 64), "id:"...)
	buf = append(buf, "alice"...)
	first := string(buf)
	buf = buf[:3]
	buf = append(buf, "bob"...)
	fmt.Println(first, string(buf))
}
