package main

import (
	"fmt"
	_ "unsafe" // for go:linkname

	"example.com/slot_linkname/lib"
)

//go:linkname other example.com/slot_linkname/lib.slots
var other [4][]byte

func main() {
	lib.Put(0, []byte("aaaa"))
	old := other[0]
	lib.Put(0, []byte("bbbb"))
	fmt.Println(string(old))
}
