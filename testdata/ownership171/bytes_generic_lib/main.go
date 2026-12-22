package main

import (
	"fmt"

	"example.com/bytes_generic_lib/lib"
)

func main() { fmt.Printf("%q %q\n", lib.Strings(3), lib.Lines[[]byte](3)) }
