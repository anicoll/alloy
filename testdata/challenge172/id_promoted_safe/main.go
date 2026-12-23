// id_promoted_safe: a method promoted from an embedded pointer stores a copy.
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
		x.last = append([]byte{}, b...)
	}
}

type wrap struct{ *box }

func run(sizes []int) int {
	w := wrap{&box{}}
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		w.set(b)
		total += tally(b)
	}
	return total + 100000*tally(w.last)
}

func main() { fmt.Println(run([]int{6, 5, 6})) }
