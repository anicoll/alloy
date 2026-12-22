// The positive control: three buffers that all end with their iteration.
package main

import "fmt"

func sum(b []byte) (n int) {
	for _, x := range b {
		n += int(x)
	}
	return n
}

func main() {
	out, total := "", 0
	for i := range 5 {
		a := make([]byte, 3)
		b := make([]byte, 3+i)
		total += sum(a) + sum(b)
		a[0] = byte('a' + i)
		copy(b, a)
		if i%2 == 1 {
			continue
		}
		c := make([]byte, i)
		total = total*2 + sum(c) + cap(a) + cap(b) + cap(c)
		for j := range c {
			c[j] = 'c'
		}
		out += string(a[:1]) + string(b[:1]) + string(c)
	}
	fmt.Println(out, total)
}
