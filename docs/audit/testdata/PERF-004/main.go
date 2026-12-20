// PERF-004 probe: attribution under same-line allocations and generic code.
// Run: see README.md in this directory.
package main

import (
	"os"
	"runtime"
	"runtime/pprof"
)

var sink [][]byte

func twoOnOneLine(n int) {
	a, b := make([]byte, 1024), make([]byte, 2048) // two sites, one line
	sink = append(sink[:0], a[:n], b[:n])
}

func generic[T any](n int) {
	for i := 0; i < 1; i++ {
		buf := make([]byte, 4096) // site inside a generic function
		sink = append(sink[:0], buf[:n])
	}
}

func single(n int) {
	buf := make([]byte, 8192)
	sink = append(sink[:0], buf[:n])
}

func main() {
	if len(os.Args) < 3 { // a second argument keeps the default 512 KiB sampling rate
		runtime.MemProfileRate = 1
	}
	for i := 0; i < 1000; i++ {
		twoOnOneLine(1)
		generic[int](1)
		generic[string](1)
		single(1)
	}
	runtime.GC()
	f, _ := os.Create(os.Args[1])
	pprof.Lookup("allocs").WriteTo(f, 0)
	f.Close()
}
