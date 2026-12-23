package main

import "fmt"

type cache struct{ slots [2][]byte }

func put(p **cache, ps, qs []*cache, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	copy(ps, qs)
	(*p).slots[0] = d
}

func main() {
	a := &cache{}
	ps := []*cache{a}
	put(&ps[0], nil, nil, []byte("aaaa"))
	func() {
		defer func() { fmt.Println(recover() != nil) }()
		put(&ps[0], ps, []*cache{nil}, []byte("bbbb"))
	}()
	fmt.Println(string(a.slots[0]))
}
