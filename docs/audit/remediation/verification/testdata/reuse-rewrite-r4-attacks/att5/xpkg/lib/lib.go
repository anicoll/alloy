package lib

import "runtime"

var Sum int
var Peak uint64

func Measure() {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	if h := m.HeapAlloc >> 20; h > Peak {
		Peak = h
	}
}

type S struct{ Cb func(int) }

func (s *S) Visit(depth int) {
	for i := 0; i < 2; i++ {
		buf := make([]byte, 1<<20)
		for j := 0; j < len(buf); j += 4096 {
			buf[j] = byte(j)
		}
		Sum += int(buf[4096])
		if depth > 0 && i == 0 {
			s.Cb(depth - 1)
		}
		if depth == 0 && i == 1 {
			Measure()
		}
	}
}
