package main

type A struct{ a, b, c, d, e, f string }
type B struct{ a, b, c, d, e, f A }
type BB struct{ a, b, c, d, e, f B }
type C struct{ a, b, c, d, e, f BB; p *int }
type A2 struct{ a, b, c, d, e, f int }
type B2 struct{ a, b, c, d, e, f A2 }
type BB2 struct{ a, b, c, d, e, f B2 }
type C2 struct{ a, b, c, d, e, f BB2; p *bool }

func f(r C, s C2) (x int) {
	var v any = r
	if x == 0 { v = s }
	w := &v
	switch t := (*w).(type) {
	case C: x = len(t.a.a.a.a)
	case C2: x = t.a.a.a.a
	}
	m := map[any]any{1: r, 2: s}
	if q, ok := m[1].(C); ok { x += len(q.a.a.a.b) }
	return x
}
func g(r C, s C2) int { z := struct{ c C; s C2 }{r, s}; p := &z; if r.p != nil { p = new(struct{ c C; s C2 }) }; c := p.c; d := p.s; return len(c.a.a.a.a) + d.a.a.a.a }
func main() { println(f(C{}, C2{}), g(C{}, C2{}))
	for i := range 3 { x := make([]byte, i+1); println(len(x)) } }
