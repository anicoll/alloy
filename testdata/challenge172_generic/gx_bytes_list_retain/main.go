// gx_bytes_list_retain: the converted buffer goes into a generic linked list.
package main

import "fmt"

type text interface{ ~string | ~[]byte }

type raw []byte

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v
	}
}

type node[T any] struct {
	val  T
	next *node[T]
}

type list[T text] struct{ head *node[T] }

func (l *list[T]) push(v T) { l.head = &node[T]{v, l.head} }

func (l *list[T]) load(sizes []int) {
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		l.push(T(b))
	}
}

func (l *list[T]) show() {
	for n := l.head; n != nil; n = n.next {
		fmt.Println(string(n.val))
	}
}

type loader interface {
	load(sizes []int)
	show()
}

func fresh[T text]() loader { return &list[T]{} }

func main() {
	sizes := []int{6, 4, 5}
	s := &list[string]{}
	s.load(sizes)
	s.show()
	r := fresh[raw]()
	r.load(sizes)
	r.show()
}
