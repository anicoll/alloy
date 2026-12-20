package main

import (
	"fmt"
	"runtime"
)

type Blob struct{ Data []byte }

type Item struct {
	ID    int
	Child *Blob
}

func heapMiB() uint64 {
	runtime.GC()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc >> 20
}

//go:noinline
func fill(items []Item, i int) {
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

func serve(reqs <-chan int, done chan<- struct{}) {
	for n := range reqs {
		fmt.Println("heap MiB at top of iteration (previous batch is finished):", heapMiB())
		items := make([]Item, n)
		fill(items, n)
		fmt.Println("batch", use(items))
	}
	done <- struct{}{}
}

func main() {
	reqs := make(chan int)
	done := make(chan struct{})
	go serve(reqs, done)
	for i := 1; i <= 3; i++ {
		reqs <- 4
	}
	close(reqs)
	<-done
	fmt.Println("final heap MiB:", heapMiB())
}
