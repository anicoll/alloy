package main

import (
	"fmt"
	"reflect"
)

type log[T string | []byte] struct{ lines []T }

func (l *log[T]) Run(n int) {
	var alloyReuseStorage []byte
	for i := 0; i < n; i++ {
		alloyReuseN := n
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

func main() {
	a := &log[string]{}
	a.Run(3)
	fmt.Printf("%q\n", a.lines)
	b := &log[[]byte]{}
	v := reflect.New(reflect.TypeFor[log[[]byte]]())
	v.MethodByName("Run").Call([]reflect.Value{reflect.ValueOf(3)})
	b.lines = [][]byte((*log[[]byte])(v.UnsafePointer()).lines)
	fmt.Printf("%q\n", b.lines)
}

// alloyReuseMaxRetain_0 bounds the buffer retained by an alloy-generated reuse loop.
const alloyReuseMaxRetain_0 = 1048576
