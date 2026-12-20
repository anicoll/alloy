package main

import (
	"bytes"
	"fmt"
	"time"
)

var sum int
var g []byte
var gm = map[int][]byte{}
var gf func() byte

var _ = bytes.NewReader
var _ = time.Millisecond

func use(v byte) { sum = sum*31 + int(v) }
func consume(p []byte, done chan<- int) { v := p[0]; done <- int(v) }
func rd(p []byte)                       { use(p[0]) }
func keepG(p []byte)                    { g = p }
func keepVia(p []byte)                  { keepG(p) }
func capt(p []byte)                     { gf = func() byte { return p[0] } }

type W struct{ p []byte }

func fin() { fmt.Println(sum) }

func f() {
	b := make([]byte, 8)
	b[0] = 3
	for i := 0; i < 3; i++ {
		use(b[0])
		use(b[1])
	}
	fmt.Print("")
}
func main() { f(); fin() }
