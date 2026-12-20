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
	b := make([]byte, 16, 16)
	b[0] = 1
	{
		dst := make([]byte, 4)
		copy(dst, b)
		use(dst[0])
	}
	if T {
		read(b)
	} else {
		if T {
			for _, x5 := range b[:1] {
				use(x5)
			}
		}
	}
	v6 := b[:1][:1]
	_ = v6
	if T {
		v8 := v6
		_ = v8
	} else {
		read(v6)
	}
}

func mk2() []byte {
	b := make([]byte, 16, 16)
	b[0] = 2
	return b
}

func unit2() { f2(mk2()) }

func f2(p []byte) {
	for _, x10 := range p[:1] {
		use(x10)
	}
	p[0] = byte(11)
	v12 := append(p, byte(12))
	_ = v12
}

func unit3() {
	b := make([]byte, 9, 16)
	b[0] = 3
	v13 := pass(b)
	_ = v13
	v14 := pass(b)
	_ = v14
}

func main() {
	unit1()
	unit2()
	unit3()
	fmt.Println(sum)
}
