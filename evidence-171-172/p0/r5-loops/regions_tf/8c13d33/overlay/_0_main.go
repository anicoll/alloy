package main

import (
	"fmt"
	"reflect"
)

type log[T string | []byte] struct{ lines []T }

func (l *log[T]) Run(n int) {
	var alloyRegionSlab []byte
	for i := range n {
		alloyRegionOff := 0

		alloyReuseN := n
		var x []byte
		if alloyReuseN > 0 && alloyReuseN <= alloyReuseMaxRetain_0 {
			alloyRegionM := int(alloyReuseN)
			if alloyRegionOff+alloyRegionM > alloyReuseMaxRetain_0 {
				x = make([]byte, alloyReuseN)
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
				x = alloyRegionSlab[alloyRegionOff : alloyRegionOff+alloyRegionM : alloyRegionOff+alloyRegionM]
				alloyRegionOff += alloyRegionM
				for alloyReuseI := range x {
					x[alloyReuseI] = 0
				}
			}
		} else {
			x = make([]byte, alloyReuseN)
		}
		alloyReuseN1 := n
		var y []byte
		if alloyReuseN1 > 0 && alloyReuseN1 <= alloyReuseMaxRetain_0 {
			alloyRegionM1 := int(alloyReuseN1)
			if alloyRegionOff+alloyRegionM1 > alloyReuseMaxRetain_0 {
				y = make([]byte, alloyReuseN1)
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
				y = alloyRegionSlab[alloyRegionOff : alloyRegionOff+alloyRegionM1 : alloyRegionOff+alloyRegionM1]
				alloyRegionOff += alloyRegionM1
				for alloyReuseI1 := range y {
					y[alloyReuseI1] = 0
				}
			}
		} else {
			y = make([]byte, alloyReuseN1)
		}
		x[0] = byte('a' + i)
		copy(y, x)
		l.lines = append(l.lines, T(x), T(y))
	}
	fmt.Printf("%q\n", l.lines)
}

func main() {
	new(log[string]).Run(3)
	v := reflect.New(reflect.TypeFor[log[[]byte]]())
	v.MethodByName("Run").Call([]reflect.Value{reflect.ValueOf(3)})
}

// alloyReuseMaxRetain_0 bounds the buffer retained by an alloy-generated reuse loop.
const alloyReuseMaxRetain_0 = 1048576
