package main

type copies struct{ out []string }

func (c *copies) Run(n int) {
	for i := range n {
		/*line main.go:11:2*/ b := make([]byte, n)
		b[0] = byte('a' + i)
		c.out = append(c.out, string(b))
	}
}
