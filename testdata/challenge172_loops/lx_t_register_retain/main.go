// lx_t_register_retain: the record is stored as an interface value by a method
// of another type.
package main

import "fmt"

type handler interface{ handle() string }

type echo struct{ s string }

func (e *echo) handle() string { return e.s + e.s }

type mux struct{ hs []handler }

func (m *mux) add(h handler) *mux { m.hs = append(m.hs, h); return m }

func main() {
	m := &mux{}
	for _, w := range []string{"a", "b", "c"} {
		e := &echo{w}
		m = m.add(e)
	}
	for _, h := range m.hs {
		fmt.Print(h.handle(), " ")
	}
	fmt.Println()
}
