// Command dup_arg: a helper passes one buffer to two parameters and only the
// second is retained.
package main

import "fmt"

var sink []byte

func keep(a, b []byte) { a[1] = 0; sink = b }

func outer(p []byte) { keep(p, p) }

func main() {
	n := 64
	for i := 0; i < 3; i++ {
		b := make([]byte, n)
		b[0] = byte('a' + i)
		if i == 0 {
			outer(b)
		}
	}
	fmt.Println(string(sink[:1]))
}
