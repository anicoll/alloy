package main

import "fmt"

type graphNode struct {
	v    byte
	next *graphNode
	prev *graphNode
}

// The same cyclic cohort, but also published through a package-level
// root: retention is process-lifetime and unbounded, so the site is
// unknown rather than a region candidate.
var globalCycleRoot *graphNode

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
	globalCycleRoot = head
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
