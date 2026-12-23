package main

import (
	"fmt"

	"example.com/slotlib/lib"
)

func main() {
	c := &lib.Cache{}
	lib.Fill(c, []byte("aaaa"))
	old := c.Get(0)
	c.Put(0, []byte("bbbb"))
	fmt.Println(string(old))
}
