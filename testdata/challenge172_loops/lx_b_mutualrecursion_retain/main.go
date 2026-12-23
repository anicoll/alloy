// lx_b_mutualrecursion_retain: two mutually recursive functions shorten the
// view and the last one stores it.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

type box struct{ v [][]byte }

func even(x *box, b []byte, k int) {
	if k == 0 {
		x.v = append(x.v, b)
		return
	}
	odd(x, b[1:], k-1)
}

func odd(x *box, b []byte, k int) { even(x, b[:len(b)-1], k-1) }

func main() {
	sizes := []int{9, 8, 9}
	var x box
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+6*i))
		even(&x, b, 2*i)
	}
	for _, v := range x.v {
		fmt.Println(string(v))
	}
}
