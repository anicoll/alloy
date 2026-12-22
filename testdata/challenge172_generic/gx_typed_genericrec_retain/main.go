// gx_typed_genericrec_retain: the record type is itself generic and one instance keeps it.
package main

import (
	"fmt"
	"reflect"
)

type entry[K any] struct {
	key  K
	data *int
	pos  int
}

type table[K any] struct {
	Keep  bool
	Pages [][]entry[K]
	Total int
}

var one = 1

func (t *table[K]) Fill(k K, sizes []int) {
	for i, n := range sizes {
		page := make([]entry[K], n)
		for j := range page {
			page[j] = entry[K]{k, &one, 10*i + j}
		}
		t.Total = t.Total*3 + page[0].pos + *page[0].data
		if t.Keep {
			t.Pages = append(t.Pages, page)
		}
	}
}

func main() {
	a := &table[int]{}
	a.Fill(4, []int{5, 3, 4})
	fmt.Println(a.Total, len(a.Pages))
	b := &table[string]{Keep: true}
	reflect.ValueOf(b).MethodByName("Fill").Call([]reflect.Value{reflect.ValueOf("k"), reflect.ValueOf([]int{5, 3, 4})})
	for _, p := range b.Pages {
		fmt.Println(p[0].key, p[0].pos, len(p))
	}
}
