// lx_t_tree_retain: every node is linked under the node made in the round
// before.
package main

import "fmt"

type node struct {
	name  string
	child *node
}

func main() {
	root := &node{name: "root"}
	cur := root
	for _, w := range []string{"a", "b", "c"} {
		n := &node{name: w}
		cur.child = n
		cur = n
	}
	k := 0
	for n := root; n != nil && k < 9; n = n.child {
		fmt.Print(n.name, " ")
		k++
	}
	fmt.Println()
}
