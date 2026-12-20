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
	b := make([]byte, 16, 16)
	b[0] = 1
	v1 := b
	_ = v1
	read(v1)
}

func main() {
	unit1()
	fmt.Println(sum)
}
