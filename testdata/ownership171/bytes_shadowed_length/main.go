// The length is that of the outer d. The copy reads the new d, so it overwrites
// nothing and the buffer must still be zeroed.
package main

import "fmt"

func sum(b []byte) (n int) {
	for _, x := range b {
		n += int(x)
	}
	return n
}

func main() {
	d := []byte("abcd")
	for range 3 {
		d := make([]byte, len(d))
		copy(d, d)
		fmt.Println(sum(d))
		d[0] = 9
	}
}
