// nx_t_owner_deep: the callee climbs three links from the record before it stores it.
package main

import "fmt"

type level struct {
	up    *level
	first *rec
}

type rec struct {
	n  int
	at *level
}

func link(r *rec) {
	l := r.at
	for l.up != nil {
		l = l.up
	}
	if l.first == nil {
		l.first = r
	}
}

func run() {
	top := &level{}
	for i := range 3 {
		r := &rec{}
		r.n = i + 1
		r.at = &level{up: &level{up: top}}
		link(r)
	}
	fmt.Println(top.first.n)
}

func main() { run() }
