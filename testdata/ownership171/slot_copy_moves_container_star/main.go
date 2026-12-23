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
	a, b := &cache{}, &cache{}
	ps := []*cache{a}
	put(&ps[0], nil, nil, []byte("aaaa"))
	put(&ps[0], ps, []*cache{b}, []byte("bbbb"))
	fmt.Println(string(a.slots[0]), string(b.slots[0]))
}
