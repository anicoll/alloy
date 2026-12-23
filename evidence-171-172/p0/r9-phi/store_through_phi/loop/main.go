package main

import "fmt"

var kept []byte

func keep(b []byte) int {
	cur := b
	dst := &cur
	for range 2 {
		*dst = cur
		dst = &kept
	}
	return len(cur)
}
func main() {

	n := 3
	var out []string
	for i := range 4 {
		b := make([]byte, n)
		b[0] = byte(97 + i)
		keep(b)
		if i > 0 {
			out = append(out, string(prev[:1]))
		}
		prev = kept
	}
	fmt.Println(out, string(prev[:1]))
}

var prev []byte
