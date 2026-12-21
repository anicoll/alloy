package main

import (
	"fmt"
	"runtime"
)

var sink int

//go:noinline
func work(msgs []string) {
	for _, m := range msgs {
		var buf []byte
		buf = append(buf, 'a')
		buf = append(buf, '!')
		buf = append(buf, byte(len(m)))
		sink += len(buf)
	}
}

func main() {
	msgs := []string{"a", "bb", "ccc", "dddd"}
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	for i := 0; i < 100000; i++ {
		work(msgs)
	}
	runtime.ReadMemStats(&after)
	fmt.Println("mallocs per call:", float64(after.Mallocs-before.Mallocs)/100000, "bytes per call:", (after.TotalAlloc-before.TotalAlloc)/100000)
}
