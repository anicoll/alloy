package main

import "fmt"

type text interface{ ~string | ~[]byte }

type log[T text] struct {
	n     int
	lines []T
}

func (l *log[T]) Run() {
	var alloyReuseStorage []byte
	for i := 0; i < l.n; i++ {
		alloyReuseN := l.n
		var b []byte
		if alloyReuseN >= 0 && alloyReuseN <= alloyReuseMaxRetain_0 {
			if alloyReuseStorage == nil || cap(alloyReuseStorage) < int(alloyReuseN) {
				alloyReuseStorage = make([]byte, alloyReuseN)
			}
			b = alloyReuseStorage[:alloyReuseN:alloyReuseN]
			for alloyReuseI := range b {
				b[alloyReuseI] = 0
			}
		} else {
			b = make([]byte, alloyReuseN)
		}
		b[0] = byte('a' + i)
		l.lines = append(l.lines, T(b))
	}
}

func (l *log[T]) Print() { fmt.Printf("%q\n", l.lines) }

type runner interface {
	Run()
	Print()
}

func main() {
	x := &log[string]{n: 3}
	x.Run()
	x.Print()
	var r runner = &log[[]byte]{n: 3}
	r.Run()
	r.Print()
}

// alloyReuseMaxRetain_0 bounds the buffer retained by an alloy-generated reuse loop.
const alloyReuseMaxRetain_0 = 1048576
