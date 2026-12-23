package main

func alloc(pp **[]byte)               { *pp = new([]byte) }
func allocR(pp **[]byte, n int)       { if n == 0 { *pp = new([]byte); return }; allocR(pp, n-1) }
func put(p *[]byte, v []byte)         { *p = v }
func putR(p *[]byte, v []byte, n int) { if n == 0 { *p = v; return }; putR(p, v, n-1) }
func size() int                       { return 3 }

func a1() {
	var keep []byte
	for i := range 4 {
		x := make([]byte, size())
		y := make([]byte, size())
		x[0], y[0] = byte(i+1), byte(i+5)
		var q *[]byte
		alloc(&q)
		put(q, y)
		if i == 0 { keep = *q }
		println(x[0], y[0])
	}
	println("a1", keep[0])
}
func a2() {
	var keep []byte
	for i := range 4 {
		x := make([]byte, size())
		y := make([]byte, size())
		x[0], y[0] = byte(i+1), byte(i+5)
		var q *[]byte
		allocR(&q, 2)
		putR(q, y, 2)
		if i == 0 { keep = *q }
		println(x[0], y[0])
	}
	println("a2", keep[0])
}
var gl *[]byte
func allocG(pp **[]byte) { gl = new([]byte); *pp = gl }
func a3() {
	for i := range 4 {
		x := make([]byte, size())
		y := make([]byte, size())
		x[0], y[0] = byte(i+1), byte(i+5)
		var q *[]byte
		allocG(&q)
		if i == 0 { put(q, y) }
		if i > 0 { println((*gl)[:0] == nil) }
		println(x[0], y[0])
	}
}
func a4() {
	q := new(*[]byte)
	var keep *[]byte
	for i := range 4 {
		x := make([]byte, size())
		y := make([]byte, size())
		x[0], y[0] = byte(i+1), byte(i+5)
		allocR(q, 1)
		putR(*q, y, 1)
		if i == 0 { keep = *q }
		println(x[0], y[0])
	}
	println("a4", (*keep)[0])
}
func main() { a1(); a2(); a3(); a4() }
