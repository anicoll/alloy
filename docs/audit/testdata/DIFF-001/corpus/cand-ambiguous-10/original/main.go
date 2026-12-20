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
	b := make([]byte, 16, 16)
	b[0] = 1
	v1 := b
	_ = v1
	use(v1[0])
	v3 := v1[:1][:1]
	_ = v3
	v4 := v1[:1][:1]
	_ = v4
	read(v1)
}

func unit2() {
	b := make([]byte, 8, 16)
	b[0] = 2
	var wg sync.WaitGroup
	done := make(chan int, 8)
	var gr int
	_ = &wg
	_ = done
	_ = gr
	v6 := b
	var i6 interface{} = v6
	use(i6.([]byte)[0])
	_ = v6
	v7 := b
	_ = v7
	go consume(v7, done)
	for i9 := 0; i9 < 2; i9++ {
		if F {
			sink = v6
		}
	}
	defer func() { use(v6[0]) }()
	use(byte(<-done))
	use(byte(gr))
	wg.Wait()
	use(byte(gr))
}

func unit3() {
	b := make([]byte, 16, 16)
	b[0] = 3
	use(b[0])
	gm[14] = b
}

func main() {
	unit1()
	unit2()
	unit3()
	fmt.Println(sum)
}
