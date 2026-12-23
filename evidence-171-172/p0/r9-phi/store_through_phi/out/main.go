package main

import "fmt"

func put(o *[]byte, b []byte) int {
	cur := b
	dst := &cur
	if o != nil {
		dst = o
	}
	*dst = cur
	return len(cur)
}
func main() {
	var o []byte
	n := 3
	var out []string
	for i := range 4 {
		b := make([]byte, n)
		b[0] = byte(97 + i)
		put(&o, b)
		if i > 0 {
			out = append(out, string(prev[:1]))
		}
		prev = o
	}
	fmt.Println(out, string(prev[:1]))
}

var prev []byte
