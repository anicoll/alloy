package main

import (
	"fmt"
	"reflect"
	"runtime"
	"unsafe"
)

var _ = reflect.ValueOf
var _ = runtime.GC
var _ unsafe.Pointer

type A struct{ slots [4][]byte }

func (c *A) Put(i int, in []byte) {
	d := make([]byte, len(in))
	copy(d, in)
	c.slots[i] = d
}
func (c *A) Get(i int) string { return string(c.slots[i]) }
func peek(c *A) { p := &c.slots[0]; s := *p; _ = reflect.ValueOf(&s).Elem().Bytes() }
func main() {
	var a A
	a.Put(0, []byte("abc"))
	peek(&a)
	a.Put(0, []byte("xyz"))
	fmt.Println(a.Get(0))
}
