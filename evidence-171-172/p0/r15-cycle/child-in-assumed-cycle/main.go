package main

type T struct{ next *T }
type U struct{ t *T }

var g *T
var a any

func put2(q, r *any, p any) { *r = p; *q = p }
func put1(q *any, p any)    { *q = p }
func put2t(q, r **T, p *T)  { *r = p; *q = p }
func put2u(q, r *U, p *T)   { r.t = p; q.t = p }
func putg(q *any, p any)    { a = p; *q = p }

func two(a1, a2 *any) { c := &T{}; t := &T{next: c}; put2(a1, a2, t); g = c }
func one(a1 *any)     { c := &T{}; t := &T{next: c}; put1(a1, t); g = c }
func twoT(a1, a2 **T) { c := &T{}; t := &T{next: c}; put2t(a1, a2, t); g = c }
func twoU(a1, a2 *U)  { c := &T{}; t := &T{next: c}; put2u(a1, a2, t); g = c }
func glob(a1 *any)    { c := &T{}; t := &T{next: c}; putg(a1, t); g = c }
func plain(a1, a2 *any) { c := &T{}; t := &T{next: c}; *a1 = t; *a2 = t; g = c }
func onlyC(a1, a2 *any) { c := &T{}; t := &T{next: c}; *a1 = t; *a2 = t; _ = c }
func main()           {}
