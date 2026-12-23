// lx_t_methodvalue_retain: the method value is bound to the pointer and called
// after the loop.
package main

import "fmt"

type rec struct {
	name string
	n    int
}

func (r *rec) show() { fmt.Println(r.name, r.n) }

func main() {
	var hooks []func()
	for i, w := range []string{"a", "b", "c"} {
		r := &rec{name: w, n: i}
		hooks = append(hooks, r.show)
	}
	for _, h := range hooks {
		h()
	}
}
