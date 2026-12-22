// lx_b_linkedlist_retain: every buffer hangs off a node of a list walked after
// the loop.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

type node struct {
	data []byte
	next *node
}

func build(sizes []int) *node {
	var head *node
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('p'-4*i))
		head = &node{b, head}
	}
	return head
}

func main() {
	for p := build([]int{2, 4, 3}); p != nil; p = p.next {
		fmt.Println(string(p.data))
	}
}
