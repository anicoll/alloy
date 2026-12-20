package main

import (
	"fmt"
	"reflect"
	"unsafe"
)

type A struct{ slots [4][]byte }

func (c *A) Put(i int, in []byte) {
	d := make([]byte, len(in))
	copy(d, in)
	c.slots[i] = d
}
func (c *A) Len(i int) int { return len(c.slots[i]) }

type B struct{ slots [4][]byte }

func (c *B) Put(i int, in []byte) {
	d := make([]byte, len(in))
	copy(d, in)
	c.slots[i] = d
}
func (c *B) Len(i int) int { return len(c.slots[i]) }

type M struct{ m map[string][]byte }

func (c *M) Put(k string, in []byte) {
	d := make([]byte, len(in))
	copy(d, in)
	c.m[k] = d
}
func (c *M) Len(k string) int { return len(c.m[k]) }

type S struct{ s [][]byte }

func (c *S) Put(i int, in []byte) {
	d := make([]byte, len(in))
	copy(d, in)
	c.s[i] = d
}
func (c *S) Len(i int) int { return len(c.s[i]) }

func main() {
	var a A
	a.Put(0, []byte("aaaa"))
	// reflect-based reader
	v := reflect.ValueOf(&a).Elem().Field(0).Index(0).Bytes()
	a.Put(0, []byte("bbbb"))
	fmt.Println(string(v), a.Len(0))

	var b B
	b.Put(0, []byte("aaaa"))
	p := (*[]byte)(unsafe.Pointer(&b))
	old := *p
	b.Put(0, []byte("bbbb"))
	fmt.Println(string(old), b.Len(0))

	m := &M{m: map[string][]byte{}}
	m.Put("a", []byte("aaaa"))
	o := m.m["a"]
	m.Put("a", []byte("bbbb"))
	fmt.Println(string(o), m.Len("a"))

	s := &S{s: make([][]byte, 2)}
	s.Put(0, []byte("aaaa"))
	o2 := s.s[0]
	s.Put(0, []byte("bbbb"))
	fmt.Println(string(o2), s.Len(0))
}
