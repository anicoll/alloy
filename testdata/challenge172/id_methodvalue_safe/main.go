// id_methodvalue_safe: as id_methodvalue_retain, but the method keeps a copy.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v
	}
}

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

type box struct{ last []byte }

func (x *box) set(b []byte) {
	if x.last == nil {
		x.last = append([]byte(nil), b...)
	}
}

type wrap struct{ *box }

func run(sizes []int) int {
	w := wrap{&box{}}
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		f := w.set
		f(b)
		total += tally(b)
	}
	return total + 100000*tally(w.last)
}

func main() { fmt.Println(run([]int{6, 5, 6})) }
