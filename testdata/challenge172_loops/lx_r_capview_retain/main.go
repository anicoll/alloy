// lx_r_capview_retain: the first buffer is resliced to its capacity and that
// view is kept.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

func main() {
	var views [][]byte
	for i, n := range []int{3, 3, 3} {
		a := make([]byte, n)
		b := make([]byte, n)
		fill(a, byte('a'+3*i))
		fill(b, byte('A'+3*i))
		short := a[:1]
		views = append(views, short[:cap(short)])
	}
	fmt.Printf("%s\n", views)
}
