// Two makes on one line are two allocations: one is kept, one is not.
// Not formatted, because gofmt would separate them.
package main

import "fmt"

func main() {
	var kept [3][]byte
	n := 0
	for i := range 3 {
		b := make([]byte, i+2); c := make([]byte, i+2)
		b[0], c[0] = byte('a'+i), byte('x'+i)
		kept[i] = c
		n += int(b[0]) + int(b[1])
	}
	fmt.Printf("%q %d\n", kept, n)
}
