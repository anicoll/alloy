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

func unit3() {
	b := make([]byte, 9, 16)
	b[0] = 3
	v14 := pass(b)
	_ = v14
}

func main() {
	unit3()
	fmt.Println(sum)
}
