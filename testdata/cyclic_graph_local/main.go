package main

import "fmt"

type graphNode struct {
	v    byte
	next *graphNode
	prev *graphNode
}

// A cyclic cohort built in a loop and reachable only through a local
// head: ownership is closed locally, but traversal termination and
// bounded retention are not proved, so this remains a region
// candidate and must never become a release candidate in v1.
func buildCycle(n int) *graphNode {
	var head, tail *graphNode
	for i := 0; i < n; i++ {
		nd := &graphNode{v: byte(i)}
		if head == nil {
			head = nd
		} else {
			tail.next = nd
			nd.prev = tail
		}
		tail = nd
	}
	if head != nil {
		tail.next = head
		head.prev = tail
	}
	return head
}

func consumeCycle(p *graphNode, out chan<- byte) {
	out <- p.v + p.next.v + p.prev.v
}

func launch(out chan<- byte) {
	head := buildCycle(3)
	go consumeCycle(head, out)
}

func main() {
	out := make(chan byte)
	launch(out)
	fmt.Println(<-out)
}
