package main

import "fmt"

type A struct{ out []string }
type B struct{ out [][]byte }

func (a *A) Run(n int) {
	var alloyReuseStorage []byte
	for i := 0; i < n; i++ {
//line x.go:10:1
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
//line main.go:12
		b[0] = byte('a' + i)
		a.out = append(a.out, string(b))
	}
}

func (a *B) Run(n int) {
	var alloyReuseStorage1 []byte
	for i := 0; i < n; i++ {
//line x.go:10:1
		alloyReuseN1 := n
		var b []byte
		if alloyReuseN1 >= 0 && alloyReuseN1 <= alloyReuseMaxRetain_0 {
			if alloyReuseStorage1 == nil || cap(alloyReuseStorage1) < int(alloyReuseN1) {
				alloyReuseStorage1 = make([]byte, alloyReuseN1)
			}
			b = alloyReuseStorage1[:alloyReuseN1:alloyReuseN1]
			for alloyReuseI1 := range b {
				b[alloyReuseI1] = 0
			}
		} else {
			b = make([]byte, alloyReuseN1)
		}
//line main.go:22
		b[0] = byte('a' + i)
		a.out = append(a.out, b)
	}
}

func main() {
	a := &A{}
	a.Run(3)
	b := &B{}
	var r interface{ Run(int) } = b
	r.Run(3)
	fmt.Printf("%q %q\n", a.out, b.out)
}

// alloyReuseMaxRetain_0 bounds the buffer retained by an alloy-generated reuse loop.
const alloyReuseMaxRetain_0 = 1048576
