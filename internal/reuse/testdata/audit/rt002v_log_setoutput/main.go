package main

import (
	"fmt"
	"log"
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

type W struct{}

var depthv int

func (W) Write(p []byte) (int, error) { walk(depthv - 1); return len(p), nil }
func walk(depth int) {
	for i := 0; i < 2; i++ {
		buf := make([]byte, 1<<20)
		use(buf)
		if depth > 0 && i == 0 {
			depthv = depth
			log.Print("x")
		}
		if depth == 0 && i == 1 {
			measure()
		}
	}
}

func main() {
	log.SetOutput(W{})
	log.SetFlags(0)
	walk(100)
	fmt.Println("heap MiB at deepest point:", peak, sum)
}
