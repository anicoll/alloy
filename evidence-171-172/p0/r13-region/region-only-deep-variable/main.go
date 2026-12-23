package main

type T struct {
	next *T
	p    *[]byte
}

var gT *T

func size() int { return 3 }

func main() {
	for i := range 4 {
		x := make([]byte, size())
		y := make([]byte, size())
		x[0], y[0] = byte(i+1), byte(i+5)
		var v []byte
		t := &T{next: &T{p: &v}}
		if i == 0 {
			gT = t
		}
		v = y
		println(x[0], y[0])
	}
	println((*gT.next.p)[0])
}
