// Command b runs the instance that keeps the buffers.
package main

import (
	"fmt"

	"example.com/bytes_second_main/lib"
)

func main() {
	l := &lib.Log[[]byte]{}
	l.Run(3)
	fmt.Printf("%q\n", l.Lines)
}
