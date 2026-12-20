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

var req = make(chan int)
var done = make(chan bool)

func worker() {
	for d := range req {
		go run(d)
	}
}
func run(d int) { walk(d); done <- true }
func walk(depth int) {
	for i := 0; i < 2; i++ {
		buf := make([]byte, 1<<20)
		use(buf)
		if depth > 0 && i == 0 {
			req <- depth - 1
			<-done
		}
		if depth == 0 && i == 1 {
			measure()
		}
	}

}

func main() {
	go worker()
	walk(100)
	fmt.Println("heap MiB at deepest point:", peak, sum)
}
