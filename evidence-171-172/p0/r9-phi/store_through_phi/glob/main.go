package main

import "fmt"

var kept []byte

func keep(b []byte, c bool) int {
	cur := b
	dst := &cur
	if c {
		dst = &kept
	}
	*dst = cur
	return len(cur)
}
func main() {

	n := 3
	var out []string
	for i := range 4 {
		b := make([]byte, n)
		b[0] = byte(97 + i)
		keep(b, len(b) > 0)
		if i > 0 {
			out = append(out, string(prev[:1]))
		}
		prev = kept
	}
	fmt.Println(out, string(prev[:1]))
}

var prev []byte
