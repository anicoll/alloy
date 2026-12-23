package main

type T struct{ next *T; b []byte }

var g *any
var h **T

// h leads to c only; g leads to t and to c.
func behind(x bool) {
	c := &T{}
	t := &T{next: c}
	var w any
	v := c
	if x { w = &v } else { w = t }
	g = &w
	h = &v
}

func behindLate(x bool) {
	c := &T{}
	t := &T{next: c}
	v := c
	var w any
	if x { w = &v } else { w = t }
	h = &v
	g = &w
}

var gg *any
func two(x bool) {
	c := &T{}
	t := &T{next: c}
	var w any
	v := c
	var u any = &v
	if x { w = &v } else { w = t }
	g = &w
	gg = &u
}

func main() { behind(true); behindLate(true); two(true) }
