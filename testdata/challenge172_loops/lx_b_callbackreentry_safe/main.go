// lx_b_callbackreentry_safe: a callback re-enters the function while the outer
// buffer is live, so each active call needs its own.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

var visit func(depth int) string

func walk(depth int) string {
	out := ""
	for i := range 2 {
		b := make([]byte, depth+2)
		fill(b, byte('a'+8*depth+3*i))
		if depth > 0 {
			out += visit(depth - 1)
		}
		out += string(b) + " "
	}
	return out
}

func main() {
	visit = walk
	fmt.Println(walk(2))
}
