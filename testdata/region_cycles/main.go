package main

import "fmt"

type Node struct {
	Next, Prev *Node
	V          int
}

func use(n *Node) int { return n.V + n.Next.V }

// twoCycle: a local two-node cycle that dies with the function.
func twoCycle() int {
	a := &Node{V: 1}
	b := &Node{V: 2}
	a.Next = b
	b.Next = a
	return use(a)
}

// doublyLinked: a local doubly linked list built in a loop.
func doublyLinked(n int) int {
	head := &Node{}
	tail := head
	for i := 0; i < n; i++ {
		nd := &Node{V: i}
		tail.Next = nd
		nd.Prev = tail
		tail = nd
	}
	return use(head)
}

// returnedCycle: a cyclic aggregate returned to the caller.
func returnedCycle() *Node {
	a := &Node{V: 1}
	b := &Node{V: 2}
	a.Next = b
	b.Next = a
	return a
}

var alias *Node

// cycleWithAlias leaks one member of the cycle.
func cycleWithAlias() int {
	a := &Node{V: 1}
	b := &Node{V: 2}
	a.Next = b
	b.Next = a
	alias = b
	return use(a)
}

var global *Node

// cycleGlobal keeps the whole cycle reachable from a global.
func cycleGlobal() {
	a := &Node{V: 1}
	b := &Node{V: 2}
	a.Next = b
	b.Next = a
	global = a
}

// spanning: two roots both reference the same node.
func spanning() int {
	shared := &Node{V: 9}
	a := &Node{V: 1, Next: shared}
	b := &Node{V: 2, Next: shared}
	return use(a) + use(b)
}

// spanningCycles: two cyclic roots share one member.
func spanningCycles() int {
	s := &Node{V: 9}
	a1 := &Node{V: 1}
	a2 := &Node{V: 2}
	b1 := &Node{V: 3}
	b2 := &Node{V: 4}
	a1.Next, a2.Next = a2, a1
	b1.Next, b2.Next = b2, b1
	a1.Prev = s
	b1.Prev = s
	return use(a1) + use(b1)
}

// runtimeTopology: the graph's edges depend on runtime input.
func runtimeTopology(links []int) int {
	nodes := make([]*Node, len(links))
	for i := range nodes {
		nodes[i] = &Node{V: i}
	}
	for i, l := range links {
		if l >= 0 && l < len(nodes) {
			nodes[i].Next = nodes[l]
		}
	}
	return nodes[0].V
}

func main() {
	fmt.Println(twoCycle(), doublyLinked(3), returnedCycle().V, cycleWithAlias(), runtimeTopology([]int{1, 0}), spanning(), spanningCycles())
	cycleGlobal()
}
