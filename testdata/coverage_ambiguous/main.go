package main

import "fmt"

var sink1, sink2 []byte
var n = 4

// Both allocations deliberately share one source line: a profile
// sample for that line is ambiguous and must be preserved as such
// rather than attributed to either site.
func main() {
	a, b := make([]byte, n), make([]byte, n)
	sink1 = a
	sink2 = b
	fmt.Println(sink1[0] + sink2[0])
}
