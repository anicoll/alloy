// lx_b_lengthonce_safe: the length expression has a side effect and runs once
// per round.
package main

import "fmt"

func main() {
	calls := 0
	next := func() int { calls++; return 3 + calls%2 }
	t := 0
	for t < 20 {
		b := make([]byte, next())
		b[0]++
		t += len(b) + int(b[0])
	}
	fmt.Println(calls, t)
}
