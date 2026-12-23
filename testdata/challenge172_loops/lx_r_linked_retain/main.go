// lx_r_linked_retain: the nodes of a list hold the second buffer of every
// round.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

type node struct {
	next *node
	key  []byte
}

func main() {
	var head *node
	for i, n := range []int{2, 3, 4} {
		scratch := make([]byte, n)
		key := make([]byte, n)
		fill(scratch, byte('a'+2*i))
		for j := range key {
			key[j] = scratch[n-1-j]
		}
		head = &node{head, key}
	}
	for p := head; p != nil; p = p.next {
		fmt.Print(string(p.key), " ")
	}
	fmt.Println()
}
