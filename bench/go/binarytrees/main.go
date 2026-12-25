package main

import "fmt"

type Node struct{ left, right *Node }

func build(depth int) *Node {
	if depth == 0 {
		return &Node{}
	}
	return &Node{build(depth - 1), build(depth - 1)}
}

func check(n *Node) int {
	total := 1
	if n.left != nil {
		total += check(n.left)
	}
	if n.right != nil {
		total += check(n.right)
	}
	return total
}

func main() {
	maxDepth := 18
	long := build(maxDepth)
	for d := 4; d <= maxDepth; d += 2 {
		iters := 1 << (maxDepth - d + 4)
		sum := 0
		for i := 0; i < iters; i++ {
			sum += check(build(d))
		}
		fmt.Printf("%d trees of depth %d check: %d\n", iters, d, sum)
	}
	fmt.Printf("long lived tree of depth %d check: %d\n", maxDepth, check(long))
}
