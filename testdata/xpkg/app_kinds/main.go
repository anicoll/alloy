package main

import (
	"io"

	"example.com/kinds"
)

var keep []byte

func main() {
	b := kinds.Fresh(8) // returned to the caller, used locally
	println(len(b))
	println(kinds.Temp(4))
	kinds.Remember(4)
	kinds.Emit(io.Discard, 4)
	println(len(kinds.Grow(3)))
}
