// sx_embeddedrange_retain: the range variable is a copy of a struct that
// embeds the container.
package main

import "fmt"

type attrs struct {
	a [2][]byte
}

func (t *attrs) SetAttr(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	t.a[i] = d
}

type item struct {
	id int
	attrs
}

func main() {
	items := make([]item, 2)
	for i := range items {
		items[i].id = i
		items[i].SetAttr(0, []byte{'k', byte('0' + i)})
	}
	for i, it := range items {
		items[i].SetAttr(0, []byte("--"))
		fmt.Println(it.id, string(it.a[0]), string(items[i].a[0]))
	}
}
