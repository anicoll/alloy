// Command a runs the instance that copies.
package main

import (
	"fmt"

	"example.com/bytes_second_main/lib"
)

func main() {
	l := &lib.Log[string]{}
	l.Run(3)
	fmt.Printf("%q\n", l.Lines)
}
