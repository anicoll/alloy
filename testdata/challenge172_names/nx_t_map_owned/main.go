// nx_t_map_owned: the record files itself in an index it points to.
package main

import "fmt"

type rec struct {
	n     int
	index map[int]*rec
}

func link(r *rec) { r.index[r.n] = r }

func run() {
	index := map[int]*rec{}
	for i := range 3 {
		r := &rec{}
		r.n = i
		r.index = index
		link(r)
	}
	for i := range 3 {
		fmt.Println(index[i].n)
	}
}

func main() { run() }
