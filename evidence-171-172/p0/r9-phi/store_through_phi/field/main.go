package main

import "fmt"

type cache struct {
	last []byte
	hits int
}

func (c *cache) put(b []byte, keep bool) {
	cur := b
	dst := &cur
	if keep {
		dst = &c.last
	}
	*dst = cur
	c.hits += len(cur)
}
func main() {
	c := &cache{}
	n := 3
	var out []string
	for i := range 4 {
		b := make([]byte, n)
		b[0] = byte(97 + i)
		c.put(b, len(b) > 0)
		if i > 0 {
			out = append(out, string(prev[:1]))
		}
		prev = c.last
	}
	fmt.Println(out, string(prev[:1]))
}

var prev []byte
