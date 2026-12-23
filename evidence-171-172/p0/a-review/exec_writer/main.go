package main

import (
"fmt"
"os/exec"
)

type cache struct{ slots [4][]byte }

func (c *cache) put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

func (c *cache) show(i int) string { return string(c.slots[i]) }

func sink(b []byte) (n int) {
	for _, x := range b {
		n = n*31 + int(x)
	}
	return n
}
var g [4][]byte
func gput(i int, v []byte) { d := make([]byte, len(v)); copy(d, v); g[i] = d }
type w struct{}
func (w) Write(b []byte) (int, error) { gput(0, b); return len(b), nil }
func main() { gput(0, []byte("aaaa")); c := exec.Command("printf", "bbbb"); c.Stdout = w{}; old := g[0]; c.Run(); fmt.Println(string(old)) }
