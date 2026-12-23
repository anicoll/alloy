package main

import "fmt"

var a, b2 []byte

func rotate(b []byte, odd bool) int {
	x, y := b, b
	p, q := &x, &y
	if odd {
		p = &a
	} else {
		q = &b2
	}
	*p, *q = y, x
	return len(x) + len(y)
}

func main() {
	n := 2
	for i := range 6 {
		b := make([]byte, n)
		b[0] = byte('a' + i)
		rotate(b, i%2 == 1)
		fmt.Printf("%q %q\n", a, b2)
	}
}
