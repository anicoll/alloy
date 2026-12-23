package main

import "fmt"

type text interface{ ~string | ~[]byte }

type log[T text] struct {
	n     int
	lines []T
}

func (l *log[T]) Run() {
	var alloyRegionSlab []byte
	for i := 0; i < l.n; i++ {
		alloyRegionOff := 0

		alloyReuseN := l.n
		var b []byte
		if alloyReuseN > 0 && alloyReuseN <= alloyReuseMaxRetain_0 {
			alloyRegionM := int(alloyReuseN)
			if alloyRegionOff+alloyRegionM > alloyReuseMaxRetain_0 {
				b = make([]byte, alloyReuseN)
			} else {
				if cap(alloyRegionSlab) < alloyRegionOff+alloyRegionM {
					alloyRegionGrown := 2 * cap(alloyRegionSlab)
					if alloyRegionGrown < alloyRegionM {
						alloyRegionGrown = alloyRegionM
					}
					if alloyRegionGrown > alloyReuseMaxRetain_0 {
						alloyRegionGrown = alloyReuseMaxRetain_0
					}
					alloyRegionSlab = make([]byte, alloyRegionGrown)
					alloyRegionOff = 0
				}
				b = alloyRegionSlab[alloyRegionOff : alloyRegionOff+alloyRegionM : alloyRegionOff+alloyRegionM]
				alloyRegionOff += alloyRegionM
				for alloyReuseI := range b {
					b[alloyReuseI] = 0
				}
			}
		} else {
			b = make([]byte, alloyReuseN)
		}
		alloyReuseN1 := l.n
		var c []byte
		if alloyReuseN1 > 0 && alloyReuseN1 <= alloyReuseMaxRetain_0 {
			alloyRegionM1 := int(alloyReuseN1)
			if alloyRegionOff+alloyRegionM1 > alloyReuseMaxRetain_0 {
				c = make([]byte, alloyReuseN1)
			} else {
				if cap(alloyRegionSlab) < alloyRegionOff+alloyRegionM1 {
					alloyRegionGrown1 := 2 * cap(alloyRegionSlab)
					if alloyRegionGrown1 < alloyRegionM1 {
						alloyRegionGrown1 = alloyRegionM1
					}
					if alloyRegionGrown1 > alloyReuseMaxRetain_0 {
						alloyRegionGrown1 = alloyReuseMaxRetain_0
					}
					alloyRegionSlab = make([]byte, alloyRegionGrown1)
					alloyRegionOff = 0
				}
				c = alloyRegionSlab[alloyRegionOff : alloyRegionOff+alloyRegionM1 : alloyRegionOff+alloyRegionM1]
				alloyRegionOff += alloyRegionM1
				for alloyReuseI1 := range c {
					c[alloyReuseI1] = 0
				}
			}
		} else {
			c = make([]byte, alloyReuseN1)
		}
		b[0] = byte('a' + i)
		copy(c, b)
		l.lines = append(l.lines, T(b))
		l.lines = append(l.lines, T(c))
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
