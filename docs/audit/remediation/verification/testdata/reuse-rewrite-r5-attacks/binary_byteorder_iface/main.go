package main

import (
	"encoding/binary"
	"fmt"
	"runtime"
	"strings"
	"sync"
)

var _ = strings.ToUpper
var _ sync.Mutex
var sum int
var peak uint64

func heapMiB() uint64 {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc >> 20
}
func measure() {
	if h := heapMiB(); h > peak {
		peak = h
	}
}
func use(buf []byte) {
	for j := 0; j < len(buf); j += 4096 {
		buf[j] = byte(j)
	}
	sum += int(buf[4096])
}
var f func(int)
type bo struct{}
func (bo) PutUint16(b []byte, v uint16) {}
func (bo) PutUint32(b []byte, v uint32) {}
func (bo) PutUint64(b []byte, v uint64) {}
func (bo) Uint32(b []byte) uint32 { return 0 }
func (bo) Uint64(b []byte) uint64 { return 0 }
func (bo) String() string { return "" }
func (bo) Uint16(b []byte) uint16 { if sum >= 0 { f(int(b[0])) }; return 0 }
func walk(depth int) {
	for i := 0; i < 2; i++ {
		buf := make([]byte, 1<<20)
		use(buf)
		var o binary.ByteOrder = binary.BigEndian
		if depth > 0 { o = bo{} }
		if i == 0 { b2 := []byte{byte(depth - 1), 0}; _ = o.Uint16(b2) }
		if depth == 0 && i == 1 { measure() }
	}
}

func main() {
	f = func(d int) { walk(d) }
	walk(100)
	fmt.Println("heap MiB at deepest point:", peak, sum)
}
