package main

import "fmt"

func sum(p []byte) (n int) {
	for _, c := range p {
		n += int(c)
	}
	return n
}

// The inner d copies itself, so every byte must be zero in every iteration.
func main() {
	d := []byte("abcd")
	for k := 0; k < 3; k++ {
		d := make([]byte, len(d))
		copy(d, d)
		fmt.Println(sum(d))
		for j := range d {
			d[j] = byte(k + j + 1)
		}
	}
}
