package tests

import (
	"strings"
	"testing"
)

// Programs with structs and enums that borrow, all of which could read memory
// that was freed or moved, or put a borrow where nothing follows it. Each is
// refused with the given error first.
//
// They share Tok, which borrows a piece of a text, and P, a parser that borrows
// the text and also owns a buffer.
const viewDecls = `
type Tok struct { text &string; n int }

type P struct { src &string; pos int; buf string; toks []Tok }

func mk(s string) P { return P{src: s, buf: "b" + fmt.Sprint(1)} }

func (p mut P) next() Tok { p.pos++; return Tok{text: p.src[p.pos-1:p.pos]} }

func str() string { return "abc" + fmt.Sprint(123456789) }

`

var viewMistakes = []struct{ name, src, want string }{
	// Text that a view borrows changes, moves or ends.
	{"src_changed", `func main() { s := str(); t := Tok{text: s}; s += "more"; fmt.Println(t.text) }`,
		`cannot change "s" while "t" still refers to it`},
	{"src_changed_after_next", `func main() { s := str(); p := mk(s); t := p.next(); s += "x"; fmt.Println(t.text) }`,
		`cannot change "s" while "t" still refers to it`},
	{"src_moved", `func eat(s own string) {}
func main() { s := str(); t := Tok{text: s}; eat(s); fmt.Println(t.text) }`,
		`cannot move "s" while "t" still refers to it`},
	{"ret_local", `func f() Tok { s := str(); return Tok{text: s} }
func main() { fmt.Println(f().text) }`,
		`cannot return a reference to local variable "s"`},
	{"ret_local_list", `func f() []Tok { s := str(); return []Tok{Tok{text: s}} }
func main() { fmt.Println(len(f())) }`,
		`cannot return a reference to local variable "s"`},
	{"src_dropped_after_next", `func f() Tok { s := str(); p := mk(s); return p.next() }
func main() { fmt.Println(f().text) }`,
		`cannot return a reference to local variable "s"`},
	{"next_after_parser_gone_src_gone", `func main() { t := Tok{text: "x"}; { s := str(); p := mk(s); t = p.next() }; fmt.Println(t.text) }`,
		`"s" does not live long enough: "t" still refers to it after it is gone`},
	{"outlive_block", `func main() { t := Tok{text: "x"}; { s := str(); t = Tok{text: s} }; fmt.Println(t.text) }`,
		`"s" does not live long enough: "t" still refers to it after it is gone`},
	{"outlive_block_field", `func main() { t := Tok{text: "x"}; { s := str(); t.text = s }; fmt.Println(t.text) }`,
		`"s" does not live long enough: "t" still refers to it after it is gone`},
	{"outlive_box", `func main() { b := box(Tok{text: "x"}); { s := str(); b.text = s }; fmt.Println(b.text) }`,
		`"s" does not live long enough: "b" still refers to it after it is gone`},
	{"outlive_list", `func main() { ts := []Tok{}; { s := str(); ts.append(Tok{text: s}) }; fmt.Println(ts[0].text) }`,
		`"s" does not live long enough: "ts" still refers to it after it is gone`},
	{"outlive_map", `func main() { m := map[string]Tok{}; { s := str(); m["a"] = Tok{text: s} }; fmt.Println(m["a"].unwrap().text) }`,
		`"s" does not live long enough: "m" still refers to it after it is gone`},
	{"list_elem_text_src", `func main() { ts := []Tok{}; x := ""; _ = x; { s := str(); ts.append(Tok{text: s}); }; for _, t := range ts { fmt.Println(t.text) } }`,
		`"s" does not live long enough: "ts" still refers to it after it is gone`},
	{"loop_carried", `func main() { p := mk("x"); for i := 0; i < 2; i++ { s := str(); fmt.Println(p.src); p = mk(s) } }`,
		`cannot change "s" while "p" still refers to it`},
	{"from_used", `func pick(a string, b string) &string { return a }
func main() { a := str(); k := pick(a, "b"); a += "x"; fmt.Println(k) }`,
		`cannot change "a" while "k" still refers to it`},
	{"anon", `func mkt(s string) struct{ x &string } { return struct{ x &string }{x: s} }
func main() { h := mkt("x"); { s := str(); h = mkt(s) }; fmt.Println(h.x) }`,
		`"s" does not live long enough: "h" still refers to it after it is gone`},
	{"type_cycle", `type A struct {
	b Option[*B]
	x &string
}

type B struct {
	a Option[*A]
}

func main() {
	var b B = B{a: None}
	{
		s := "abc" + fmt.Sprint(12345678)
		b.a = Some(&A{b: None, x: &s})
	}
	match &b.a {
		Some(a) => fmt.Println(a.x)
		None => fmt.Println("None")
	}
}`,
		`"s" does not live long enough: "b" still refers to it after it is gone`},
	{"local_type", `func opt(s string) Option[&string] { return Some(s) }

func f[T any](v own T, mk func(string) T) string {
	type H struct{ x T }
	h := H{x: v}
	{
		s := "abc" + fmt.Sprint(12345678)
		h.x = mk(s)
	}
	return fmt.Sprint(h.x)
}

func main() { fmt.Println(f(opt("a"), opt)) }`,
		`"s" does not live long enough: "h" still refers to it after it is gone`},
	{"drop_sees", `type D struct { t &string }
func (d mut D) drop() { fmt.Println(d.t) }
func main() { d := D{t: "x"}; { s := str(); d = D{t: s} } }`,
		`"s" does not live long enough: "d" still refers to it after it is gone`},

	// A result borrows from the value itself, or from what it holds.
	{"from_then_change", `func (p P) key() &string { return p.buf }
func main() { p := mk("x"); k := p.key(); p.buf = str(); fmt.Println(k) }`,
		`cannot change "p.buf" while "k" still refers to it`},
	{"ret_own_buf", `func (p mut P) key() &string { return p.buf }
func main() { p := mk("x"); k := p.key(); p.buf = str(); fmt.Println(k) }`,
		`cannot change "p.buf" while "k" still refers to it`},
	{"ret_own_buf_tok", `func (p P) key() Tok { return Tok{text: p.buf} }
func main() { p := mk("x"); k := p.key(); p.buf = str(); fmt.Println(k.text) }`,
		`cannot change "p.buf" while "k" still refers to it`},
	{"ret_own_buf_window", `func (p P) key() &string { return p.buf[1:] }
func main() { p := mk("x"); k := p.key(); p.buf = str(); fmt.Println(k) }`,
		`cannot change "p.buf" while "k" still refers to it`},
	{"ret_own_buf_changed", `func (p mut P) take() Tok { return Tok{text: p.buf} }
func main() { p := mk("x"); a := p.take(); b := p.take(); p.buf = str(); fmt.Println(a.text, b.text) }`,
		`cannot change "p" while "a" still refers to it`},
	{"ret_own_elem", `func (p P) peek() &Tok { return p.toks[0] }
func main() { p := mk("x"); k := p.peek(); p.toks.clear(); fmt.Println(k.text) }`,
		`cannot change "p.toks" while "k" still refers to it`},
	{"ret_own_elem_opt", `func (p P) peek() Option[&Tok] { return p.toks.first() }
func main() { p := mk("x"); k := p.peek(); p.toks.clear(); fmt.Println(k.unwrap().text) }`,
		`cannot change "p.toks" while "k" still refers to it`},
	{"ret_own_match", `func (p P) peek() &string { q := p; r := q.buf; return r }
func main() { p := mk("x"); k := p.peek(); p.buf = str(); fmt.Println(k) }`,
		`cannot change "p.buf" while "k" still refers to it`},
	{"box_view_own", `type Q struct { p *P }
func (q Q) buf() &string { return q.p.buf }
func main() { q := Q{p: box(mk("x"))}; b := q.buf(); q.p.buf = str(); fmt.Println(b, str()) }`,
		`cannot change "q.p.buf" while "b" still refers to it`},
	{"map_view_own", `type Q struct { m map[string]P }
func (q Q) buf() Option[&P] { return q.m.get("a") }
func main() { q := Q{m: map[string]P{}}; q.m["a"] = mk("x"); b := q.buf(); q.m.clear(); fmt.Println(b.unwrap().buf, str()) }`,
		`cannot change "q.m" while "b" still refers to it`},
	{"nested_view_own", `type Q struct { p P }
func (q Q) buf() &string { return q.p.buf }
func main() { q := Q{p: mk("x")}; b := q.buf(); q.p.buf = str(); fmt.Println(b, str()) }`,
		`cannot change "q.p.buf" while "b" still refers to it`},
	{"list_first", `func main() { s := str(); ts := []Tok{Tok{text: s}}; a := ts.first(); ts.clear(); fmt.Println(a.unwrap().text) }`,
		`cannot change "ts" while "a" still refers to it`},
	{"generic_ref", `func id[T any](x T) &T { return x }
func main() { r := id(Tok{text: "x"}); { s := str(); p := mk(s); r = id(p.next()) }; fmt.Println(r.text) }`,
		`cannot return a reference to local variable "x"`},
	{"generic_storage", `func at[T any](x T) &T { return x }
func main() { p := mk("x"); q := at(p); p.buf = str(); fmt.Println(q.buf) }`,
		`cannot change "p.buf" while "q" still refers to it`},
	{"indirect_from", `func (p P) key() &string { return p.buf }
func main() { p := mk("x"); f := func(q P) &string { return q.key() }; k := f(p); p.buf = str(); fmt.Println(k) }`,
		`cannot change "p.buf" while "k" still refers to it`},
	{"indirect_storage", `func use(f func(P) &string, p mut P) &string { k := f(p); p.buf = str(); return k }
func main() { p := mk("x"); fmt.Println(use(func(q) => q.buf, p)) }`,
		`cannot change "p.buf" while "k" still refers to it`},
	{"opt_ret", `func f(a string, b string) Option[&string] { if len(a) > 3 { return Some(b) }; return None }
func main() { a := str(); k := Some(a[:]); { b := str(); k = f(a, b) }; fmt.Println(k, str()) }`,
		`"b" does not live long enough: "k" still refers to it after it is gone`},
	{"rec_ret_self", `func (p mut P) f(n int) &string { if n == 0 { return p.buf }; if n == 1 { return p.src }; return p.f(n - 1) }
func main() { p := mk("x"); k := p.f(5); p.buf = str(); fmt.Println(k) }`,
		`cannot change "p.buf" while "k" still refers to it`},
	{"mut_rec_ret", `func a(x string, y string, n int) &string { if n == 0 { return x }; return b(y, x, n - 1) }
func b(x string, y string, n int) &string { return a(x, y, n) }
func main() { x := str(); y := str(); k := a(x, y, 1); y = "z" + str(); fmt.Println(k) }`,
		`cannot change "y" while "k" still refers to it`},
	{"ref_view_elem_change", `type Q struct { ts &[]Tok }
func (q Q) get() &Tok { return q.ts[0] }
func main() { s := str(); ts := []Tok{Tok{text: s}}; q := Q{ts: ts}; t := q.get(); ts.clear(); fmt.Println(t.text, str()) }`,
		`cannot change "ts" while "t" still refers to it`},
	{"ref_to_view_elem", `type Q struct { t &Tok }
func (q Q) get() &string { return q.t.text }
func f() &string { s := str(); return Q{t: Tok{text: s}}.get() }
func main() { fmt.Println(f(), str()) }`,
		`cannot return a reference to a temporary value`},
	{"g_top", `type Stack[T any] struct { items []T }
func (s mut Stack[T]) push(v own T) { s.items.append(v) }
func (s mut Stack[T]) pop() Option[T] { return s.items.pop() }
func (s Stack[T]) top() &T { return s.items[0] }
func main() { s := str(); q := Stack[Tok]{}; q.push(Tok{text: s}); t := q.top(); q.items.clear(); fmt.Println(t.text, str()) }`,
		`cannot change "q.items" while "t" still refers to it`},
	{"g_pop", `type Stack[T any] struct { items []T }
func (s mut Stack[T]) push(v own T) { s.items.append(v) }
func (s mut Stack[T]) pop() Option[T] { return s.items.pop() }
func (s Stack[T]) top() &T { return s.items[0] }
func f() Tok { q := Stack[Tok]{}; s := str(); q.push(Tok{text: s}); return q.pop().unwrap() }
func main() { fmt.Println(f().text, str()) }`,
		`cannot return a reference to local variable "s"`},
	{"g_src", `type Stack[T any] struct { items []T }
func (s mut Stack[T]) push(v own T) { s.items.append(v) }
func (s mut Stack[T]) pop() Option[T] { return s.items.pop() }
func (s Stack[T]) top() &T { return s.items[0] }
func main() { s := str(); q := Stack[Tok]{}; q.push(Tok{text: s}); t := q.pop().unwrap(); s += "x"; fmt.Println(t.text, str()) }`,
		`cannot change "s" while "t" still refers to it`},

	// A call stores what it is given.
	{"store_param", `func (p mut P) reset(s string) { p.src = s }
func main() { p := mk("x"); { s := str(); p.reset(s) }; fmt.Println(p.src) }`,
		`"s" does not live long enough: "p" still refers to it after it is gone`},
	{"store_param_tok", `func (p mut P) add(t Tok) { p.toks.append(t) }
func main() { p := mk("x"); { s := str(); p.add(Tok{text: s}) }; fmt.Println(p.toks[0].text) }`,
		`"s" does not live long enough: "p" still refers to it after it is gone`},
	{"store_param_whole", `func (p mut P) set(q P) { p.src = q.src }
func main() { p := mk("x"); { s := str(); p.set(mk(s)) }; fmt.Println(p.src) }`,
		`"s" does not live long enough: "p" still refers to it after it is gone`},
	{"store_param_replace", `func (p mut P) set(t own Tok) Tok { return replace(p.toks[0], t) }
func main() { p := mk("x"); p.toks.append(Tok{text: "x"}); { s := str(); p.set(Tok{text: s}) }; fmt.Println(p.toks[0].text) }`,
		`"s" does not live long enough: "p" still refers to it after it is gone`},
	{"store_param_swap", `func sw(p mut P, q mut P) { swap(p, q) }
func main() { p := mk("x"); { s := str(); q := mk(s); sw(p, q) }; fmt.Println(p.src) }`,
		`"s" does not live long enough: "p" still refers to it after it is gone`},
	{"store_own_param", `func (p mut P) add(s own string) { p.src = s }
func main() { p := mk("x"); p.add(str()); fmt.Println(p.src, str()) }`,
		`cannot store a borrowed value through "p", which outlives this function`},
	{"store_own_contents_buf", `func (p mut P) add(q P) { p.src = q.buf }
func main() { p := mk("x"); { q := mk("y"); p.add(q) }; fmt.Println(p.src, str()) }`,
		`"q" does not live long enough: "p" still refers to it after it is gone`},
	{"store_optionlist", `func (p mut P) add(ts []Tok) { for _, t := range ts { p.toks.append(t) } }
func main() { p := mk("x"); { s := str(); p.add([]Tok{Tok{text: s}}) }; fmt.Println(p.toks[0].text, str()) }`,
		`"s" does not live long enough: "p" still refers to it after it is gone`},
	{"store_plain_in_opt", `func (p mut P) add(o Option[&string]) { if Some(s) := o { p.src = s } }
func main() { p := mk("x"); { s := str(); p.add(Some(s)) }; fmt.Println(p.src, str()) }`,
		`"s" does not live long enough: "p" still refers to it after it is gone`},
	{"store_ptr_tok", `type Q struct { t &P }
func set(q mut Q, p P) { q.t = p }
func main() { a := mk("x"); q := Q{t: a}; { p := mk(str()); set(q, p) }; fmt.Println(q.t.buf, str()) }`,
		`"this value" does not live long enough: "q" still refers to it after it is gone`},
	{"store_ref_then_change", `type Q struct { t &P }
func set(q mut Q, p P) { q.t = p }
func main() { a := mk("x"); b := mk("y"); q := Q{t: a}; set(q, b); b.buf = str(); fmt.Println(q.t.buf, str()) }`,
		`cannot change "b.buf" while "q" still refers to it`},
	{"store_view_ref_inner", `type Q struct { t &Tok }
func (q mut Q) set(t Tok) { q.t = t }
func main() { q := Q{t: Tok{text: "a"}}; { s := str(); q.set(Tok{text: s}) }; fmt.Println(q.t.text, str()) }`,
		`cannot store a borrowed value through "q", which outlives this function`},
	{"store_then_return", `func (p mut P) add(t Tok) Tok { p.toks.append(t); return p.toks[0] }
func f() Tok { p := mk("x"); s := str(); return p.add(Tok{text: s}) }
func main() { fmt.Println(f().text, str()) }`,
		`cannot return a reference to local variable "s"`},
	{"assign_whole_param", `func re(p mut P, q own P) { p = q }
func main() { p := mk("x"); { s := str(); re(p, mk(s)) }; fmt.Println(p.src, str()) }`,
		`"s" does not live long enough: "p" still refers to it after it is gone`},
	{"chain_store", `func a(p mut P, t Tok) { b(p, t) }
func b(p mut P, t Tok) { p.toks.append(t) }
func main() { p := mk("x"); { s := str(); a(p, Tok{text: s}) }; fmt.Println(p.toks[0].text, str()) }`,
		`"s" does not live long enough: "p" still refers to it after it is gone`},
	{"reset_change", `func (p mut P) reset(s string) { p.src = s }
func main() { p := mk("x"); s := str(); p.reset(s); s += "more"; fmt.Println(p.src, str()) }`,
		`cannot change "s" while "p" still refers to it`},
	{"swap_two", `func sw(a mut P, b mut P) { swap(a, b) }
func main() { p := mk("x"); { s := str(); q := mk(s); sw(p, q) }; fmt.Println(p.src, str()) }`,
		`"s" does not live long enough: "p" still refers to it after it is gone`},
	{"loop_poison", `func (p mut P) add(t Tok) { p.toks.append(t) }
func main() { p := mk("x"); for i := 0; i < 3; i++ { s := str(); p.add(Tok{text: s}) }; fmt.Println(p.toks[0].text, str()) }`,
		`cannot change "s" while "p" still refers to it`},
	{"match_bind_store", `func (p mut P) add(t Tok) { match p.toks[0] { x => { x.text = t.text } } }
func main() { p := mk("x"); p.toks.append(Tok{text: "x"}); { s := str(); p.add(Tok{text: s}) }; fmt.Println(p.toks[0].text, str()) }`,
		`"s" does not live long enough: "p" still refers to it after it is gone`},
	{"list_push_plain", `func push(ts mut []Tok, s string) { ts.append(Tok{text: s}) }
func main() { ts := []Tok{}; { s := str(); push(ts, s) }; fmt.Println(ts[0].text, str()) }`,
		`"s" does not live long enough: "ts" still refers to it after it is gone`},
	{"map_put", `func put(m mut map[string]Tok, s string) { m[s.clone()] = Tok{text: s} }
func main() { m := map[string]Tok{}; { s := str(); put(m, s) }; fmt.Println(m, str()) }`,
		`"s" does not live long enough: "m" still refers to it after it is gone`},
	{"rec_store", `func f(p mut P, s string, n int) { if n == 0 { p.src = s; return }; f(p, s, n - 1) }
func main() { p := mk("x"); { s := str(); f(p, s, 3) }; fmt.Println(p.src, str()) }`,
		`"s" does not live long enough: "p" still refers to it after it is gone`},
	{"mut_rec_store", `func f(p mut P, s string, n int) { if n > 0 { g(s, p, n) } }
func g(s string, p mut P, n int) { if n == 1 { p.src = s } else { f(p, s, n - 1) } }
func main() { p := mk("x"); { s := str(); f(p, s, 3) }; fmt.Println(p.src, str()) }`,
		`"s" does not live long enough: "p" still refers to it after it is gone`},
	{"g_push", `type Stack[T any] struct { items []T }
func (s mut Stack[T]) push(v own T) { s.items.append(v) }
func (s mut Stack[T]) pop() Option[T] { return s.items.pop() }
func (s Stack[T]) top() &T { return s.items[0] }
func main() { q := Stack[Tok]{}; { s := str(); q.push(Tok{text: s}) }; fmt.Println(q.top().text, str()) }`,
		`"s" does not live long enough: "q" still refers to it after it is gone`},
	{"replace_out", `func main() { p := mk("x"); { s := str(); q := mk(s); o := replace(p, q); fmt.Println(o.src) }; fmt.Println(p.src, str()) }`,
		`"s" does not live long enough: "p" still refers to it after it is gone`},

	// A value takes a borrow of itself.
	{"self_borrow", `func f(s own string) P { return P{src: s, buf: s} }
func main() { fmt.Println(f(str()).src) }`,
		`cannot move "s" while an earlier borrow still refers to it`},
	{"self_borrow_list", `func (p mut P) bad() { p.toks.append(Tok{text: p.buf}) }
func main() { p := mk("x"); p.bad(); fmt.Println(p.toks[0].text) }`,
		`cannot store a borrowed value through "p", which outlives this function`},
	{"self_borrow_local", `func main() { p := mk("x"); p.src = p.buf; fmt.Println(p.src) }`,
		`"p" can't hold a borrow of itself`},
	{"self_borrow_method", `func (p mut P) bad() { p.src = p.buf }
func main() { p := mk("x"); p.bad(); fmt.Println(p.src) }`,
		`cannot store a borrowed value through "p", which outlives this function`},
	{"store_self", `func link(p mut P) { p.src = p.buf }
func main() { p := mk("x"); link(p); q := p; q.buf = str(); fmt.Println(q.src, str()) }`,
		`cannot store a borrowed value through "p", which outlives this function`},
	{"store_self_via", `func reset(p mut P, s string) { p.src = s }
func link(p mut P) { reset(p, p.buf) }
func main() { p := mk("x"); link(p); q := p; q.buf = str(); fmt.Println(q.src, str()) }`,
		`cannot pass "p" twice to one call when the call may change it`},

	// Func values and interface values: nothing is known of the function.
	{"fnval_ret", `func key(p P) &string { return p.buf }
func main() { p := mk("x"); f := key; k := f(p); p.buf = str(); fmt.Println(k) }`,
		`cannot change "p.buf" while "k" still refers to it`},
	{"fnval_store", `func reset(p mut P, s string) { p.src = s }
func main() { p := mk("x"); f := reset; { s := str(); f(p, s) }; fmt.Println(p.src, str()) }`,
		`"s" does not live long enough: "p" still refers to it after it is gone`},
	{"fnref_store", `func add(p mut P, t Tok) { p.toks.append(t) }
func main() { p := mk("x"); f := add; { s := str(); f(p, Tok{text: s}) }; fmt.Println(p.toks[0].text, str()) }`,
		`"s" does not live long enough: "p" still refers to it after it is gone`},
	{"fnarg_store", `func reset(p mut P, s string) { p.src = s }
func ap(f func(mut P, string), p mut P, s string) { f(p, s) }
func main() { p := mk("x"); { s := str(); ap(reset, p, s) }; fmt.Println(p.src, str()) }`,
		`"s" does not live long enough: "p" still refers to it after it is gone`},
	{"iface_generic", `type R interface { get(s string) &string }
type A struct { b string }
func (a A) get(s string) &string { return a.b }
func g(r R, s string) &string { return r.get(s) }
func main() { a := A{b: str()}; k := g(a, "x"); a.b = str(); fmt.Println(k, str()) }`,
		`cannot change "a.b" while "k" still refers to it`},
	{"iface_ret", `type R interface { get(s string) &string }
type A struct { b string }
func (a A) get(s string) &string { return a.b }
func main() { rs := []R{A{b: str()}}; k := rs[0].get("x"); rs.clear(); fmt.Println(k, str()) }`,
		`cannot change "rs" while "k" still refers to it`},
	{"iface_store", `type R interface { fill(ts mut []Tok, s string) }
type A struct { n int }
func (a A) fill(ts mut []Tok, s string) { ts.append(Tok{text: s, n: a.n}) }
func main() { rs := []R{A{n: 1}}; ts := []Tok{}; { s := str(); rs[0].fill(ts, s) }; fmt.Println(ts[0].text, str()) }`,
		`"s" does not live long enough: "ts" still refers to it after it is gone`},
	{"closure_calls", `func reset(p mut P, s string) { p.src = s }
func main() { p := mk("x"); f := func(s string) { reset(p, s) }; { s := str(); f(s) }; fmt.Println(p.src, str()) }`,
		`cannot store a borrowed value into a captured variable, which outlives this function`},
	{"closure_param_store", `func main() { p := mk("x"); f := func(q mut P, t Tok) { q.toks.append(t) }; { s := str(); f(p, Tok{text: s}) }; fmt.Println(p.toks[0].text, str()) }`,
		`"s" does not live long enough: "p" still refers to it after it is gone`},
	{"store_closure", `func main() { p := mk("x"); f := func(s string) { p.src = s }; { s := str(); f(s) }; fmt.Println(p.src) }`,
		`cannot store a borrowed value into a captured variable, which outlives this function`},
	{"store_local_fn", `func main() { p := mk("x"); func set(s string) { p.src = s }; { s := str(); set(s) }; fmt.Println(p.src) }`,
		`"s" does not live long enough: "p" still refers to it after it is gone`},
	{"local_calls", `func reset(p mut P, s string) { p.src = s }
func main() { p := mk("x"); func f(s string) { reset(p, s) }; { s := str(); f(s) }; fmt.Println(p.src, str()) }`,
		`"s" does not live long enough: "p" still refers to it after it is gone`},
	{"local_func_store", `func main() { p := mk("x"); func add(t Tok) { p.toks.append(t) }; { s := str(); add(Tok{text: s}) }; fmt.Println(p.toks[0].text, str()) }`,
		`"s" does not live long enough: "p" still refers to it after it is gone`},

	// Closures that change what they hand out.
	// The go statement of a builtin borrows too: the checker once never
	// settled on it and lost the errors.
	{"go_builtin", `func main() { m := map[string]int{str(): 1}; go delete(m, "a"); fmt.Println(len(m), str()) }`,
		`cannot use "m" while a running task has exclusive access to it`},

	{"chg_direct", `func main() { xs := []string{str()}; f := func(g bool) &string { if g { xs = []string{str()} }; return xs[0] }; a := f(false); b := f(true); fmt.Println(a, b) }`,
		`cannot use "f" while "a" has exclusive access to it`},
	{"chg_fold", `func main() {
	xs := []string{str()}
	a := []int{1, 2, 3}.fold(Tok{text: "a"}, func(acc Tok, g int) Tok {
		if g > 1 {
			xs = []string{str() + "x"}
		}
		if g == 3 { return acc }
		return Tok{text: xs[0]}
	})
	fmt.Println(a)
}`,
		`cannot use "f" while an earlier borrow has exclusive access to it`},
	{"chg_generic", `func ap[T any](f func(bool) T, g bool) Option[T] { return Some(f(g)) }
func main() { xs := []string{str()}; f := func(g bool) Tok { if g { xs = []string{str()} }; return Tok{text: xs[0]} }; a := ap(f, false); b := ap(f, true); fmt.Println(a, b) }`,
		`cannot use "f" while "a" has exclusive access to it`},
	{"chg_map", `func main() { xs := []string{str()}; f := func(g int) Tok { if g > 1 { xs = []string{str()} }; return Tok{text: xs[0]} }; a := []int{1}.map(f); b := []int{2}.map(f); fmt.Println(a, b) }`,
		`map would return []Tok, and a list can't hold borrows`},
	{"chg_map_self", `func main() {
	xs := []string{str()}
	a := []int{1, 2, 3}.map(func(g int) Tok {
		if g > 1 {
			xs = []string{str() + "x"}
		}
		return Tok{text: xs[0]}
	})
	fmt.Println(a)
}`,
		`map would return []Tok, and a list can't hold borrows`},
	{"chg_mute", `func ap(f func(bool), p mut P) &string { f(true); return p.src }
func main() { xs := str(); f := func(g bool) { xs = str() }; p := mk(xs); a := ap(f, p); fmt.Println(a) }`,
		`cannot use "xs" while "f" has exclusive access to it`},
	{"chg_param", `func ap(f func(bool) &string, g bool) &string { return f(g) }
func main() { xs := []string{str()}; f := func(g bool) &string { if g { xs = []string{str()} }; return xs[0] }; a := ap(f, false); b := ap(f, true); fmt.Println(a, b) }`,
		`cannot use "f" while "a" has exclusive access to it`},
	{"chg_param_tok", `func ap(f func(bool) &string, g bool) Tok { return Tok{text: f(g)} }
func main() { xs := []string{str()}; f := func(g bool) &string { if g { xs = []string{str()} }; return xs[0] }; a := ap(f, false); b := ap(f, true); fmt.Println(a, b) }`,
		`cannot use "f" while "a" has exclusive access to it`},
	{"chg_store", `func st(ts mut []Tok, f func(bool) Tok, g bool) { ts.append(f(g)) }
func main() { xs := []string{str()}; f := func(g bool) Tok { if g { xs = []string{str()} }; return Tok{text: xs[0]} }; ts := []Tok{}; st(ts, f, false); st(ts, f, true); fmt.Println(ts) }`,
		`cannot pass "f" twice to one call when the call may change it`},
	{"chg_twice", `func ap[T any](f func(int) T) (T, T) { a := f(1); b := f(2); return (a, b) }
func main() {
	xs := []string{str()}
	a := ap(func(g int) Tok {
		if g > 1 {
			xs = []string{str() + "x"}
		}
		return Tok{text: xs[0]}
	})
	fmt.Println(a)
}`,
		`cannot use "f" while "a" has exclusive access to it`},

	// Tasks and deferred calls store later.
	{"task_add", `func add(p mut P, t Tok) { p.toks.append(t) }
func main() { p := mk("x"); { s := str(); scope { go add(p, Tok{text: s}) } }; fmt.Println(p.toks[0].text, str()) }`,
		`"s" does not live long enough: "p" still refers to it after it is gone`},
	{"task_plain", `func reset(p mut P, s string) { p.src = s }
func main() { p := mk("x"); { s := str(); scope { go reset(p, s) } }; fmt.Println(p.src, str()) }`,
		`"s" does not live long enough: "p" still refers to it after it is gone`},
	{"task_store", `func f(ts mut []Tok, t Tok) { ts.append(t) }
func main() { ts := []Tok{}; { s := str(); scope { go f(ts, Tok{text: s}) } }; fmt.Println(ts[0].text) }`,
		`"s" does not live long enough: "ts" still refers to it after it is gone`},
	{"task_std_store", `func main() { ts := []Tok{}; { s := str(); t := Tok{text: s}; scope { go func() { ts.append(t) }() } }; fmt.Println(ts[0].text, str()) }`,
		`"s" does not live long enough: "ts" still refers to it after it is gone`},
	{"task_src_changed", `func f(t Tok) { fmt.Println(t.text) }
func main() { s := str(); go f(Tok{text: s}); s += "x" }`,
		`cannot change "s" while a running task still refers to it`},
	{"task_two_mut", `func main() { s := str(); p := mk(s); scope { go p.next(); go p.next() } }`,
		`a task cannot return a borrowed value`},
	{"task_result", `func f(s string) Tok { return Tok{text: s} }
func main() { s := str(); t := go f(s); fmt.Println(t.wait().text) }`,
		`a task cannot return a borrowed value`},
	{"defer_add", `func add(p mut P, t Tok) { p.toks.append(t) }
func g(p mut P) { s := str(); defer add(p, Tok{text: s}) }
func main() { p := mk("x"); g(p); fmt.Println(p.toks[0].text, str()) }`,
		`cannot store a borrowed value through "p", which outlives this function`},
	{"defer_store", `func f(ts mut []Tok, t Tok) { ts.append(t) }
func g(ts mut []Tok) { s := str(); defer f(ts, Tok{text: s}) }
func main() { ts := []Tok{}; g(ts); fmt.Println(ts[0].text) }`,
		`cannot store a borrowed value through "ts", which outlives this function`},

	// Library functions.
	{"filter_out", `func f() []Tok { s := str(); ts := []Tok{Tok{text: s[1:]}, Tok{text: s}}; return ts.filter(func(a) => a.n == 0) }
func main() { fmt.Println(f()[0].text, str()) }`,
		`cannot return a reference to local variable "s"`},
	{"sort_by", `func f() []Tok { s := str(); ts := []Tok{Tok{text: s[1:]}, Tok{text: s}}; ts.sort_by(func(a, b) => a.text < b.text); return ts }
func main() { fmt.Println(f()[0].text, str()) }`,
		`cannot return a reference to local variable "s"`},
	{"pop_out", `func f() Tok { s := str(); ts := []Tok{Tok{text: s}}; return ts.pop().unwrap() }
func main() { fmt.Println(f().text, str()) }`,
		`cannot return a reference to local variable "s"`},
	{"map_iter", `func f() Tok { s := str(); m := map[string]Tok{}; m["a"] = Tok{text: s}; for _, v := range m { return v }; return Tok{text: ""} }
func main() { fmt.Println(f().text, str()) }`,
		`cannot return a reference to local variable "s"`},
	{"mapfn_out", `func f() []Tok { s := str(); ts := []int{1, 2}; return ts.map(func(a) => Tok{text: s[a:], n: a}) }
func main() { fmt.Println(f()[0].text, str()) }`,
		`map would return []Tok, and a list can't hold borrows`},
	{"mutex", `func main() { m := mutex(Tok{text: "x"}); { s := str(); m.set(Tok{text: s}) }; fmt.Println(m.get().text) }`,
		`"s" does not live long enough: "m" still refers to it after it is gone`},
	{"shared", `func f() shared[Tok] { s := str(); return shared(Tok{text: s}) }
func main() { fmt.Println(f().get().text) }`,
		`cannot return a reference to local variable "s"`},
	{"gen", `func main() { s := str(); p := mk(s); g := gen(own func(yield func(own int) bool) { yield(len(p.src)) }); for v := range g { fmt.Println(v) } }`,
		`own func can't capture p, which is borrowed`},

	// Where a view can't go.
	{"chan", `func main() { ch := make(chan Tok, 1); { s := str(); ch <- Tok{text: s} }; fmt.Println((<-ch).unwrap().text) }`,
		`a channel can't hold a borrow`},
	{"iface", `type S interface { show() string }
func (t Tok) show() string { return t.text.clone() }
func main() { s := str(); xs := []S{Tok{text: s}}; fmt.Println(xs[0].show()) }`,
		`Tok can't be used as S: it holds a borrow, and an interface value can't`},
	{"g_iface", `type Stack[T any] struct { items []T }
func (s mut Stack[T]) push(v own T) { s.items.append(v) }
func (s mut Stack[T]) pop() Option[T] { return s.items.pop() }
func (s Stack[T]) top() &T { return s.items[0] }
type S interface { top2() int }
func (s Stack[T]) top2() int { return len(s.items) }
func main() { q := Stack[Tok]{}; xs := []S{q}; fmt.Println(xs[0].top2()) }`,
		`Stack[Tok] can't be used as S: it holds a borrow, and an interface value can't`},
	{"own_func", `func f() func() { s := str(); t := Tok{text: s}; return own func() { fmt.Println(t.text) } }
func main() { f()() }`,
		`own func can't capture t, which is borrowed`},
	{"extern", `extern func puts(t Tok) int32
func main() { }`,
		`the parameter t can't be passed to C`},
	{"mut_field", `type M struct { x &mut int }
func main() { }`,
		`M can't contain a &mut borrow`},
	{"json", `func main() { t := json.Decode[Tok]("{}"); fmt.Println(t.unwrap().text) }`,
		`json.Decode: Tok can't be decoded: the field text is not in the JSON and has no zero value`},

	// A type made while a declared list, map, array or func type is resolved.
	{"declared_list", `type Us []U
type U struct { text &string; n int }
func main() { us := Us{}; { s := str(); us.append(U{text: s}) }; fmt.Println(us[0].text, str()) }`,
		`"s" does not live long enough: "us" still refers to it after it is gone`},
	{"declared_list_unnamed", `type Us []struct { x &string }
func main() { us := Us{}; { s := str(); us.append(struct { x &string }{x: s}) }; fmt.Println(us[0].x, str()) }`,
		`"s" does not live long enough: "us" still refers to it after it is gone`},
	{"declared_list_local", `func main() { type Us []struct { y &string }; us := Us{}; { s := str(); us.append(struct { y &string }{y: s}) }; fmt.Println(us[0].y, str()) }`,
		`"s" does not live long enough: "us" still refers to it after it is gone`},
	{"declared_list_in_itself", `type Kids []U
type U struct { kids Kids; text &string }
func main() { u := U{kids: Kids{}, text: "a"}; { s := str(); u.kids.append(U{kids: Kids{}, text: s}) }; fmt.Println(u.kids[0].text, str()) }`,
		`"s" does not live long enough: "u" still refers to it after it is gone`},
	{"declared_func", `type F func(string) U
type U struct { text &string }
func f() U { s := str(); return U{text: s} }
func main() { fmt.Println(f().text, str()) }`,
		`cannot return a reference to local variable "s"`},
	{"declared_map", `type M map[string]U
type U struct { text &string }
func main() { u := U{text: "x"}; { s := str(); u = U{text: s} }; fmt.Println(u.text, str()) }`,
		`"s" does not live long enough: "u" still refers to it after it is gone`},
	{"declared_array", `type A [2]U
type U struct { text &string }
func main() { u := U{text: "x"}; { s := str(); u = U{text: s} }; fmt.Println(u.text, str()) }`,
		`"s" does not live long enough: "u" still refers to it after it is gone`},
	{"declared_map_generic", `type M map[string]Option[*Pair[int, U]]
type Pair[A any, B any] struct { a A; b B }
type U struct { text &string }
func main() { u := Pair[int, U]{a: 1, b: U{text: "a"}}; { s := str(); u = Pair[int, U]{a: 1, b: U{text: s}} }; fmt.Println(u.b.text, str()) }`,
		`"s" does not live long enough: "u" still refers to it after it is gone`},
	{"declared_list_iface", `type I interface { show() string }
type Us []U
type U struct { text &string }
func (u U) show() string { return u.text.clone() }
func main() { var i I = U{text: "a"}; { s := str(); i = U{text: s} }; fmt.Println(i.show(), str()) }`,
		`U can't be used as I: it holds a borrow, and an interface value can't`},
	{"declared_list_chan", `type Qs []Q
type Q struct { c chan U }
type U struct { text &string }
func main() { q := Q{c: make(chan U, 1)}; { s := str(); q.c.send(U{text: s}) }; fmt.Println(q.c.recv().unwrap().text, str()) }`,
		`a channel can't hold a borrow`},

	// Windows, copies, and what a func gives back.
	{"window", `func fill(ts mut []Tok, s string) { ts[0] = Tok{text: s} }
func main() { ts := []Tok{Tok{text: "a"}, Tok{text: "b"}}; { s := str(); fill(ts[0:1], s) }; fmt.Println(ts, str()) }`,
		`"s" does not live long enough: "ts" still refers to it after it is gone`},
	{"window_tasks", `func fill(ts mut []Tok, s string) { ts[0] = Tok{text: s} }
func main() { ts := []Tok{Tok{text: "a"}, Tok{text: "b"}}; { s := str(); scope { for w := range ts.chunks_mut(1) { go fill(w, s) } } }; fmt.Println(ts, str()) }`,
		`"s" does not live long enough: "ts" still refers to it after it is gone`},
	{"window_of_a_field", `func (p mut P) bad() { s := str(); put(p.toks[1:], s) }
func put(ts mut []Tok, s string) { ts[0].text = s }
func main() { p := mk("a"); p.toks = []Tok{Tok{text: "a"}, Tok{text: "b"}}; p.bad(); fmt.Println(p.toks, str()) }`,
		`cannot store a borrowed value through "p", which outlives this function`},
	{"clone_method", `type C struct { t &string; c string }
func (c C) clone() C { return C{t: c.c, c: c.c.clone()} }
func main() { a := C{t: "a", c: str()}; b := []C{a.clone()}; d := b.clone(); b.clear(); fmt.Println(d[0].t, str()) }`,
		`clone can't return a borrow of "c" itself`},
	{"clone_in_list", `func main() { k := []Tok{}; { s := str(); ts := []Tok{Tok{text: s}}; k = ts.clone() }; fmt.Println(k[0].text, str()) }`,
		`"s" does not live long enough: "k" still refers to it after it is gone`},
	{"fold", `func main() { xs := []string{str()}; t := xs.fold(Tok{text: "a"}, func(a, x) => Tok{text: x}); xs.clear(); fmt.Println(t, str()) }`,
		`cannot change "xs" while "t" still refers to it`},

	// A closure that changes what it captured, behind a field.
	{"changing_closure", `type H struct { f &func(bool) &string }
func ap(h H, g bool) &string { return h.f(g) }
func main() { xs := []string{str()}; f := func(g bool) &string { if g { xs = []string{str()} }; return xs[0] }; h := H{f: f}; a := ap(h, false); b := ap(h, true); fmt.Println(a, b) }`,
		`cannot use "h" while "a" has exclusive access to it`},
	{"changing_closure_tasks", `type H struct { f &func() int }
func work(h H) { for range 20000 { h.f() } }
func main() { xs := []string{}; f := func() int { xs.append(str()); return len(xs) }; h := H{f: f}; scope { go work(h); go work(h) }; fmt.Println(len(xs)) }`,
		`cannot use "h" while a running task has exclusive access to it`},

	// Kept by a parameter.
	{"kept_then_changed", `func f(p mut P, xs mut []string) { p.src = xs[0]; xs.clear() }
func main() { p := mk("x"); xs := []string{str()}; f(p, xs); fmt.Println(p.src, str()) }`,
		`cannot change "xs" while "p" still refers to it`},
	{"kept_and_read_back", `func f(p mut P, s string) &string { p.toks.append(Tok{text: s}); if Some(t) := p.toks.last() { return t.text }; return "" }
func main() { k := ""[:]; { s := str(); p := mk("x"); k = f(p, s) }; fmt.Println(k, str()) }`,
		`"s" does not live long enough: "k" still refers to it after it is gone`},
	{"through_get_mut", `func set(o own Option[&mut Tok], s string) { if Some(t) := o { t.text = s } }
func main() { m := map[int]Tok{1: Tok{text: "x"}}; { s := str(); set(m.get_mut(1), s) }; fmt.Println(m[1].unwrap().text, str()) }`,
		`"s" does not live long enough: "m" still refers to it after it is gone`},

	// Put somewhere by a call, a window or a method.
	{"changing_closure_put_by_a_method", `type H struct { f &func(bool) &string }
type R struct { hs []H }
func (r mut R) on(f func(bool) &string) { r.hs.append(H{f: f}) }
func main() { xs := []string{str()}; f := func(b bool) &string { if b { xs = []string{str()} }; return xs[0] }
	r := R{hs: []H{}}; r.on(f); a := r.hs[0].f(false); b := r.hs[0].f(true); fmt.Println(a, b) }`,
		`cannot use "r.hs" while "a" has exclusive access to it`},
	{"changing_closure_for_a_method", `type H struct { f &func(bool) &string }
type I interface { two(h H) }
type X struct { n int }
func (x X) two(h H) { a := h.f(false); b := h.f(true); fmt.Println(a, b) }
func main() { is := []I{X{n: 1}}; xs := []string{str()}
	f := func(b bool) &string { if b { xs = []string{str()} }; return xs[0] }; is[0].two(H{f: f}) }`,
		`cannot use "h.f" while "a" has exclusive access to it`},
	{"window_to_window", `func main() { ts := []Tok{Tok{text: "a"}, Tok{text: "b"}}; { s := str(); a, b := ts.split_at_mut(1); k := b[0]; k.text = s; a[0] = k }; fmt.Println(ts, str()) }`,
		`"s" does not live long enough: "ts" still refers to it after it is gone`},
	{"window_and_view", `func main() { ts := []Tok{Tok{text: "a"}, Tok{text: "b"}}; s := str(); l, _ := ts.split_at_mut(1); t := (l, Tok{text: s}); k := t.1; s = str(); fmt.Println(k.text, str()) }`,
		`cannot change "s" while "k" still refers to it`},

	// Through a &mut, from beside it.
	{"beside", `func put(o own (&mut Tok, &string)) { o.0.text = o.1 }
func main() { b := Tok{text: "b"}; { s := str(); put((b, s)) }; fmt.Println(b.text, str()) }`,
		`cannot store a borrowed value through "o", which outlives this function`},
	{"beside_in_its_owner", `func f(x mut Option[&mut Tok], s string) { if Some(t) := x { t.text = s } }
type Q struct { m map[int]Tok; buf string }
func main() { q := Q{m: map[int]Tok{1: Tok{text: "x"}}, buf: str()}; o := q.m.get_mut(1); f(o, q.buf); q.buf = str(); fmt.Println(q.m[1].unwrap().text, str()) }`,
		`"q" can't hold a borrow of itself`},
	{"through_a_kept_mut", `func ref(t mut Tok) &mut Tok { return t }
func f(x mut (&mut Tok, int), y mut Tok, s string) { x = (ref(y), 1); x.0.text = s }
func main() { a := Tok{text: "a"}; b := Tok{text: "b"}; { s := str(); o := (ref(a), 1); f(o, b, s) }; fmt.Println(b, str()) }`,
		`"s" does not live long enough: "b" still refers to it after it is gone`},
}

func TestViewMistakes(t *testing.T) {
	dir := t.TempDir()
	for _, m := range viewMistakes {
		imports := "\t\"fmt\"\n"
		for _, p := range []string{"json", "sync"} {
			if strings.Contains(m.src, p+".") {
				imports += "\t\"" + p + "\"\n"
			}
		}
		firstError(t, dir, m.name, "package main\n\nimport (\n"+imports+")\n"+viewDecls+m.src+"\n", m.want)
	}
}
