package main

import (
	"sync"
	"time"
)

func spawnClosure(b []byte, ch chan int) { go func() { ch <- int(b[0]) }() }

func readSend(b []byte, ch chan int) { ch <- int(b[0]) }

func spawnNamed(b []byte, ch chan int) { go readSend(b, ch) }

func middle(b []byte, ch chan int) { spawnClosure(b, ch) }

func spawnWG(b []byte, wg *sync.WaitGroup, ch chan int) {
	wg.Go(func() { ch <- int(b[0]) })
}

func spawnTimer(b []byte, ch chan int) {
	time.AfterFunc(time.Millisecond, func() { ch <- int(b[0]) })
}

func viaClosure() {
	b := make([]byte, 8)
	b[0] = 7
	ch := make(chan int)
	spawnClosure(b, ch)
	println(<-ch)
}

func viaNamed() {
	b := make([]byte, 8)
	b[0] = 7
	ch := make(chan int)
	spawnNamed(b, ch)
	println(<-ch)
}

func viaNested() {
	b := make([]byte, 8)
	b[0] = 7
	ch := make(chan int)
	middle(b, ch)
	println(<-ch)
}

func viaWG() {
	b := make([]byte, 8)
	b[0] = 7
	ch := make(chan int, 1)
	var wg sync.WaitGroup
	spawnWG(b, &wg, ch)
	println(<-ch)
}

func viaTimer() {
	b := make([]byte, 8)
	b[0] = 7
	ch := make(chan int, 1)
	spawnTimer(b, ch)
	println(<-ch)
}

func main() {
	viaClosure()
	viaNamed()
	viaNested()
	viaWG()
	viaTimer()
}
