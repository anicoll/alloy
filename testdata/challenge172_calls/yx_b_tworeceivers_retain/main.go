// yx_b_tworeceivers_retain: add is called on a box of this round and on one that outlives the loop.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

type box struct{ held [][]byte }

func (x *box) add(b []byte) { x.held = append(x.held, b) }

func (x *box) size() int {
	t := 0
	for _, h := range x.held {
		t += len(h) * int(h[0])
	}
	return t
}

func run(sizes []int, long *box) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+4*i))
		short := &box{}
		short.add(b)
		long.add(b)
		total += short.size()
	}
	return total
}

func main() {
	long := &box{}
	fmt.Println(run([]int{5, 3, 6, 4}, long))
	fmt.Println(long.size())
}
