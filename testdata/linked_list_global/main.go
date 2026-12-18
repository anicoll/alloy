package main

import "fmt"

type node struct {
	v    byte
	next *node
}

var ghostHead *node

func buildList(n int) *node {
	var head *node
	for i := 0; i < n; i++ {
		nd := &node{v: byte(i)}
		nd.next = head
		head = nd
	}
	ghostHead = head // escapes to a global: no bounded region
	return head
}

func consumeList(p *node, out chan<- byte) {
	var sum byte
	for p != nil {
		sum += p.v
		p = p.next
	}
	out <- sum
}

func launch(out chan<- byte) {
	head := buildList(3)
	go consumeList(head, out)
}

func main() {
	out := make(chan byte)
	launch(out)
	fmt.Println(<-out)
}
