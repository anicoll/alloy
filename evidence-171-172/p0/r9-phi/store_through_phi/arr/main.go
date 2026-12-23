package main

import "fmt"

var tab [4][]byte

func keep(b []byte, i int) int {
	cur := b
	dst := &cur
	if i >= 0 {
		dst = &tab[i]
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
		keep(b, 1)
		if i > 0 {
			out = append(out, string(prev[:1]))
		}
		prev = tab[1]
	}
	fmt.Println(out, string(prev[:1]))
}

var prev []byte
