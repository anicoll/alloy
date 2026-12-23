package main

import (
	"example.com/twomain/lib"
	"fmt"
)

func main() {
	l := &lib.Log[string]{}
	l.Run(3)
	fmt.Printf("%q\n", l.Lines)
}
