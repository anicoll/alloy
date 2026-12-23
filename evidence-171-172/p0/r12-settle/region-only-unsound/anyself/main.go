package main

func wrap(p *any)            { x := *p; *p = &x }
func wrapRec(p *any, n int)  { if n == 0 { return }; x := *p; *p = &x; wrapRec(p, n-1) }
func size() int              { return 3 }

func a1() {
	var keep []byte
	for i := range 4 {
		x := make([]byte, size())
		y := make([]byte, size())
		x[0], y[0] = byte(i+1), byte(i+5)
		var v any = y
		wrap(&v)
		if i == 0 { keep = (*(v.(*any))).([]byte) }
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
		var v any = y
		wrapRec(&v, 2)
		if i == 0 { keep = (*((*(v.(*any))).(*any))).([]byte) }
		println(x[0], y[0])
	}
	println("a2", keep[0])
}
// control: inline
func a3() {
	var keep []byte
	for i := range 4 {
		x := make([]byte, size())
		y := make([]byte, size())
		x[0], y[0] = byte(i+1), byte(i+5)
		var v any = y
		z := v
		v = &z
		if i == 0 { keep = (*(v.(*any))).([]byte) }
		println(x[0], y[0])
	}
	println("a3", keep[0])
}
func main() { a1(); a2(); a3() }
