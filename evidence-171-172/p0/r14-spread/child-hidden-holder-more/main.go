package main

type T struct{ next *T; b []byte }
type G struct{ t *T }

var g *any
var h **T
var g1, h1 *T

func get(i int) *G { return pool[i] }
var pool = []*G{{}, {}}

// two results of one callee: the root goes into one, the child into the other
func twoResults() {
	c := &T{}
	t := &T{next: c}
	get(0).t = t
	get(1).t = c
}

// through a callee: c is kept in h1 only behind another store
func putg(p *T) { g1 = p }
func puth(p *T) { h1 = p }
func viaCallee() { c := &T{}; t := &T{next: c}; putg(t); puth(c) }
func viaCallee2() { c := &T{}; t := &T{next: c}; puth(c); putg(c); putg(t) }

// plain variables whose addresses are kept
type V struct { v **T; w **T }
var kv, kw **T
func vars() {
	c := &T{}; t := &T{next: c}
	v, w := t, c
	if len(pool) > 5 { v = c }
	kv = &v
	kw = &w
}
func vars3(x bool) {
	c := &T{}; t := &T{next: c}
	v, w := t, c
	p := &w
	if x { p = &v }
	kv = p   // v and w
	kw = &w  // w: c only
}
var kpp ***T
func vars4(x bool) {
	c := &T{}; t := &T{next: c}
	v, w := t, c
	p := &w
	if x { p = &v }
	kpp = &p // p -> v, w
	kw = &w  // w: c only
}
func main() { twoResults(); viaCallee(); viaCallee2(); vars(); vars3(true); vars4(true) }
