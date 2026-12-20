package main

import (
	"fmt"
	"runtime"
)

var sum int
var peak uint64

func heapMiB() uint64 {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc >> 20
}

func measure() {
	if h := heapMiB(); h > peak {
		peak = h
	}
}

func use(buf []byte) {
	for j := 0; j < len(buf); j += 4096 {
		buf[j] = byte(j)
	}
	sum += int(buf[4096])
}

type T struct{ d int }

func (t T) String() string { walk(t.d - 1); return "x" }
func walk(depth int) {
	for i := 0; i < 2; i++ {
		buf := make([]byte, 1<<20)
		use(buf)
		if depth > 0 && i == 0 {
			var a any = T{depth}
			_ = fmt.Sprint(a)
		}
		if depth == 0 && i == 1 {
			measure()
		}
	}
}

func main() {
	walk(100)
	fmt.Println("heap MiB at deepest point:", peak, sum)
}
