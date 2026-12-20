package main

import (
	"fmt"
	"reflect"
	"unsafe"
)

type Store struct{ ents [2][]byte }

func (s *Store) Put(i int, v string) {
	e := make([]byte, len(v))
	copy(e, v)
	s.ents[i] = e
}

func main() {
	s := &Store{}
	s.Put(0, "aaaa")
	viaReflect := reflect.ValueOf(s).Elem().Field(0).Index(0).Bytes() // reader 1
	hdr := (*[]byte)(unsafe.Pointer(&s.ents[0]))                       // reader 2 (aliases the header, same storage)
	keep := *hdr
	s.Put(0, "bbbb")
	fmt.Println(string(viaReflect), string(keep))
}
