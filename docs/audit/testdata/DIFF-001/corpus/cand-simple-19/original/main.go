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
	b := make([]byte, 15, 16)
	b[0] = 1
	read(b)
}

func unit2() {
	b := make([]byte, 16, 16)
	b[0] = 2
	if T {
		{
			dst := make([]byte, 4)
			copy(dst, b)
			use(dst[0])
		}
		{
			dst := make([]byte, 4)
			copy(dst, b)
			use(dst[0])
		}
	} else {
		v5 := b[0:1]
		_ = v5
	}
	v6 := b
	_ = v6
}

func unit3() {
	b := make([]byte, 16, 16)
	b[0] = 3
	read(b)
}

func main() {
	unit1()
	unit2()
	unit3()
	fmt.Println(sum)
}
