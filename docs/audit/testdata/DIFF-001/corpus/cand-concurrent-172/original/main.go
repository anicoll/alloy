package main

import (
	"fmt"
	"os"
	"sync"
)

type S struct{ p []byte }

var sink []byte
var gm = map[int][]byte{}
var sum int
var T = len(os.Args) > 0
var F = len(os.Args) > 1000

func use(v byte) { sum = sum*31 + int(v) }

var _ sync.WaitGroup

func consume(p []byte, done chan<- int) { v := p[0]; done <- int(v) }

func read(p []byte) { use(p[0]) }

func unit1() {
	b := make([]byte, 9, 16)
	b[0] = 1
	var wg sync.WaitGroup
	done := make(chan int, 8)
	var gr int
	_ = &wg
	_ = done
	_ = gr
	select {
	case done <- int(b[0]):
		use(byte(<-done))
	}
	read(b)
	use(byte(gr))
	wg.Wait()
	use(byte(gr))
}

func mk2() []byte {
	b := make([]byte, 16, 16)
	b[0] = 2
	return b
}

func unit2() { f2(mk2()) }

func f2(p []byte) {
	var wg sync.WaitGroup
	done := make(chan int, 8)
	var gr int
	_ = &wg
	_ = done
	_ = gr
	wg.Add(1)
	go func() {
		defer wg.Done()
		gr = int(p[0])
	}()
	wg.Wait()
	if F {
		sink = p
	}
	go consume(p, done)
	wg.Add(1)
	go func() {
		defer wg.Done()
		gr = int(p[0])
	}()
	wg.Wait()
	use(byte(<-done))
	use(byte(gr))
	wg.Wait()
	use(byte(gr))
}

func main() {
	unit1()
	unit2()
	fmt.Println(sum)
}
