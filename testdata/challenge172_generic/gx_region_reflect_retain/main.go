// gx_region_reflect_retain: the keeping instance is called only through reflection.
package main

import (
	"fmt"
	"reflect"
)

type text interface{ ~string | ~[]byte }

type raw []byte

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v
	}
}

// two makes a pair of buffers per size and keeps A(a) and B(c): a string
// conversion copies, a byte slice conversion shares the storage.
type two[A, B text] struct {
	as []A
	bs []B
}

func (t *two[A, B]) Run(sizes []int) {
	for i, n := range sizes {
		a := make([]byte, n)
		c := make([]byte, n+2)
		fill(a, byte('a'+i))
		fill(c, byte('n'+i))
		t.as = append(t.as, A(a))
		t.bs = append(t.bs, B(c))
	}
}

func (t *two[A, B]) Show() {
	for i := range t.as {
		fmt.Println(string(t.as[i]), string(t.bs[i]))
	}
}

type runner interface {
	Run(sizes []int)
	Show()
}

func main() {
	sizes := []int{6, 4, 5}
	s := &two[string, string]{}
	s.Run(sizes)
	s.Show()
	v := reflect.ValueOf(&two[raw, raw]{})
	v.Method(0).Call([]reflect.Value{reflect.ValueOf(sizes)})
	v.Method(1).Call(nil)
}
