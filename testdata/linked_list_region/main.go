package main

import "fmt"

type node struct {
	v    byte
	next *node
}

func buildList(n int) *node {
	var head *node
	for i := 0; i < n; i++ {
		nd := &node{v: byte(i)}
		nd.next = head
		head = nd
	}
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

// Every node is allocated in the loop below, linked only to its
// neighbours, and reachable solely through head. That is a region
// candidate: the cohort could be reclaimed together at head's last
// use if traversal termination/boundedness are proved (pending).
func launch(out chan<- byte) {
	head := buildList(3)
	go consumeList(head, out)
}

func main() {
	out := make(chan byte)
	launch(out)
	fmt.Println(<-out) // 0+1+2 = 3
}
