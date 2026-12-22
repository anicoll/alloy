// lx_t_embeddedaddress_retain: the promoted method has a pointer receiver and
// stores the address of the embedded value.
package main

import "fmt"

type base struct {
	id   int
	tags []string
}

var registry []*base

func (b *base) register() { registry = append(registry, b) }

type widget struct {
	title string
	base
}

func main() {
	for i, t := range []string{"ok", "no", "go"} {
		w := &widget{title: t}
		w.id = i + 1
		w.tags = []string{t + "!"}
		w.register()
	}
	for _, b := range registry {
		fmt.Println(b.id, b.tags)
	}
}
