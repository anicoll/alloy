package main

import "fmt"

func sum(p []byte) (n int) {
	for _, c := range p {
		n += int(c)
	}
	return n
}

func main() {
	d := []byte("abcd")
	for k := 0; k < 3; k++ {
		d := make([]byte, len(d))
		copy(d, d)
		w := make([]byte, 2+k%2)
		fmt.Println(sum(d), sum(w))
		for j := range d {
			d[j] = byte(k + j + 1)
		}
		w[0] = 9
	}
}
