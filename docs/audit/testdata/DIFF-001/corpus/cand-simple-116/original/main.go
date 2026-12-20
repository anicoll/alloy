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

func pass(p []byte) []byte { use(p[0]); return p }

func read(p []byte) { use(p[0]) }

func unit1() {
	b := make([]byte, 13, 16)
	b[0] = 1
	b[0] = byte(1)
	read(b)
	v3 := pass(b)
	_ = v3
	v4 := b[:1][:1]
	_ = v4
}

func unit2() {
	b := make([]byte, 16, 16)
	b[0] = 2
	use(b[0])
	{
		dst := make([]byte, 4)
		copy(dst, b)
		use(dst[0])
	}
	v7 := b[:1][:1]
	_ = v7
	use(b[0])
}

func main() {
	unit1()
	unit2()
	fmt.Println(sum)
}
