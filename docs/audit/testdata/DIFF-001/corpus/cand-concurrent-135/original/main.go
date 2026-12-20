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

func read(p []byte) { use(p[0]) }

func unit1() {
	b := make([]byte, 11, 16)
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

func unit2() {
	b := make([]byte, 16, 16)
	b[0] = 2
	var wg sync.WaitGroup
	done := make(chan int, 8)
	var gr int
	_ = &wg
	_ = done
	_ = gr
	wg.Add(1)
	go func() {
		defer wg.Done()
		gr = int(b[0])
	}()
	wg.Wait()
	read(b)
	for i5 := 0; i5 < 2; i5++ {
		use(b[0])
	}
	read(b)
	v8 := b
	_ = v8
	use(byte(gr))
	wg.Wait()
	use(byte(gr))
}

func main() {
	unit1()
	unit2()
	fmt.Println(sum)
}
