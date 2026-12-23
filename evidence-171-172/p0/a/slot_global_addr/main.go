package main

import "fmt"

var slots [4][]byte

func put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	slots[i] = d
}

func rd(p *[4][]byte) []byte { return p[0] }

func main() {
	put(0, []byte("aaaa"))
	old := rd(&slots)
	put(0, []byte("bbbb"))
	fmt.Println(string(old))
}
