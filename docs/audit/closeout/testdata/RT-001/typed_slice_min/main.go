package main

import (
	"fmt"
	"runtime"
	"strings"
	"time"
)

type Blob struct{ Data []byte }

type Item struct {
	ID    int
	Child *Blob
}

//go:noinline
func fill(items []Item) {
	for k := range items {
		items[k] = Item{ID: k, Child: &Blob{Data: make([]byte, 8<<20)}}
	}
}

//go:noinline
func use(items []Item) int {
	t := 0
	for k := range items {
		t += items[k].ID + len(items[k].Child.Data)
	}
	return t
}

// serve never calls runtime.GC or any unproven callee, so the re-entry proof admits it.
var sink int

func serve(reqs <-chan int) {
	for n := range reqs {
		items := make([]Item, n)
		fill(items)
		sink += use(items)
	}
}

// waitIdle returns once every other goroutine is parked on a channel receive:
// a fixed sleep measures a serving goroutine that has not got there yet.
func waitIdle() {
	buf := make([]byte, 1<<16)
	for {
		others := strings.Split(string(buf[:runtime.Stack(buf, true)]), "\n\n")[1:]
		parked := 0
		for _, g := range others {
			head, _, _ := strings.Cut(g, "\n")
			if strings.Contains(head, "[chan receive") {
				parked++
			}
		}
		if len(others) > 0 && parked == len(others) {
			return
		}
		time.Sleep(time.Millisecond)
	}
}

func heapMiB() uint64 {
	runtime.GC()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc >> 20
}

func main() {
	reqs := make(chan int)
	go serve(reqs)
	for i := 1; i <= 3; i++ {
		reqs <- 4
		waitIdle()
		// serve is now idle on its next receive: the batch is finished.
		fmt.Println("batch", sink, "heap MiB while idle:", heapMiB())
	}
	close(reqs)
}
