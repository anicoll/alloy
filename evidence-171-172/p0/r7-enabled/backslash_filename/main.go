package main

import (
	"fmt"
	"p/a"
)

func main() {
	x := &a.A{}
	x.Run(3)
	b := &A{}
	var r interface{ Run(int) } = b
	r.Run(3)
	fmt.Printf("%q %q\n", x.Out, b.Out)
}
