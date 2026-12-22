// Each record is linked in front of the previous one.
package main

import "fmt"

type node struct {
	n    int
	next *node
}

type list struct{ head *node }

func (l *list) push(x *node) {
	x.next = l.head
	l.head = x
}

func main() {
	var l list
	for i := range 3 {
		x := &node{n: i}
		l.push(x)
	}
	for x, i := l.head, 0; x != nil && i < 5; x, i = x.next, i+1 {
		fmt.Print(x.n, " ")
	}
	fmt.Println()
}
