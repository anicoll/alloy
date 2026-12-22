// A control: the buffer goes through a pointer to a number and into local
// variables, and ends with the call.
package main

import "fmt"

var total int

func use(b []byte, c bool) int {
	cur, n := b, len(b)
	at := &n
	if c {
		at = &total
	}
	*at += int(cur[0])
	cur = b[1:]
	return n + len(cur)
}

func main() {
	n := 3
	for i := range 4 {
		b := make([]byte, n)
		b[0] = byte(i)
		fmt.Print(use(b, i%2 == 0), " ")
	}
	fmt.Println(total)
}
