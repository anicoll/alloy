package tests

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anicoll/alloy/driver"
)

// Programs where a call hands on a borrow that its signature doesn't show.
// Each could read memory that was freed or moved, and is refused with the given
// error first.
//
// P borrows a text, .0 and the list .3, and also owns one, .2.
const lendDecls = `
type P = (Option[&string], int, string, []Option[&string])

func mk(s string) P { return (Some(s), 0, "b" + fmt.Sprint(1), []Option[&string]{}) }

func text(o Option[&string]) &string { return match o { Some(s) => s, None => "" } }

func str() string { return "abc" + fmt.Sprint(123456789) }

`

const shapes = `type Shape interface { Name() string }
type A struct { t string }
type B struct { n int }
func (a A) Name() string { return a.t.clone() }
func (b B) Name() string { return "b" }
`

var lendMistakes = []struct{ name, src, want string }{

	// Out of an interface value, by a type pattern.
	{"type_pattern", shapes + `func get(m Shape, d string) &string { if a A := m { return a.t }; return d }
func main() { d := str(); var m Shape = A{str()}; k := get(m, d); m = B{1}; fmt.Println(k) }`,
		`cannot change "m" while "k" still refers to it`},
	{"type_pattern_in_place", shapes + `func main() { d := str(); var k &string = d; var m Shape = A{str()}; if a A := m { k = a.t }; m = B{1}; fmt.Println(k) }`,
		`cannot change "m" while "k" still refers to it`},
	{"type_pattern_whole", shapes + `func get(m Shape) Option[&A] { if a A := m { return Some(a) }; return None }
func main() { var m Shape = A{str()}; k := get(m); m = B{1}; fmt.Println(k.unwrap().t) }`,
		`cannot change "m" while "k" still refers to it`},
	{"type_pattern_stored", shapes + `func get(out mut []Option[&string], m Shape) { if a A := m { out.append(Some(a.t)) } }
func main() { out := []Option[&string]{}; var m Shape = A{str()}; get(out, m); m = B{1}; fmt.Println(out) }`,
		`cannot change "m" while "out" still refers to it`},
	{"type_pattern_error", shapes + `func (a A) Error() string { return a.t.clone() }
func get(e error, d string) &string { return match e { a A => a.t, _ => d } }
func main() { d := str(); var e error = A{str()}; k := get(e, d); e = errorf("x"); fmt.Println(k) }`,
		`cannot change "e" while "k" still refers to it`},

	// The result borrows from the argument itself.
	{"own_buffer", `func key(p P) &string { return p.2 }
func main() { p := mk("x"); k := key(p); p.2 = str(); fmt.Println(k) }`,
		`cannot change "p" while "k" still refers to it`},
	{"own_buffer_option", `func key(p P) Option[&string] { return Some(p.2[1:]) }
func main() { p := mk("x"); k := key(p); p.2 = str(); fmt.Println(k) }`,
		`cannot change "p" while "k" still refers to it`},
	{"element", `func first(p P) &Option[&string] { return p.3[0] }
func main() { s := str(); p := mk(s); p.3.append(Some(s)); k := first(p); p.3.clear(); fmt.Println(k) }`,
		`cannot change "p" while "k" still refers to it`},
	{"text_too", `func get(p P, own_ bool) &string { if own_ { return p.2 }; return text(p.0) }
func main() { s := str(); p := mk(s); k := get(p, false); s += "x"; fmt.Println(k) }`,
		`cannot change "s" while "k" still refers to it`},
	{"through_a_call", `func key(p P) &string { return p.2 }
func key2(p P) &string { return key(p) }
func main() { p := mk("x"); k := key2(p); p.2 = str(); fmt.Println(k) }`,
		`cannot change "p" while "k" still refers to it`},
	{"recursion", `func f(p P, n int) &string { if n == 0 { return p.2 }; if n == 1 { return text(p.0) }; return f(p, n - 1) }
func main() { p := mk("x"); k := f(p, 5); p.2 = str(); fmt.Println(k) }`,
		`cannot change "p" while "k" still refers to it`},
	{"two_functions", `func a(x string, y string, n int) &string { if n == 0 { return x }; return b(y, x, n - 1) }
func b(x string, y string, n int) &string { return a(x, y, n) }
func main() { x := str(); y := str(); k := a(x, y, 1); y = "z" + str(); fmt.Println(k) }`,
		`cannot change "y" while "k" still refers to it`},
	{"generic", `func at[T any](xs []T) &T { return xs[0] }
func main() { p := mk(""); p.3.append(None); k := at(p.3); p.3.clear(); fmt.Println(k) }`,
		`cannot change "p" while "k" still refers to it`},

	// The result borrows what the argument does.
	{"text", `func get(p P) &string { return text(p.0) }
func main() { s := str(); p := mk(s); k := get(p); s += "x"; fmt.Println(k) }`,
		`cannot change "s" while "k" still refers to it`},
	{"text_after_parser", `func get(p P) &string { return text(p.0) }
func main() { k := ""[:]; { s := str(); p := mk(s); k = get(p) }; fmt.Println(k) }`,
		`"s" does not live long enough: "k" still refers to it after it is gone`},
	{"popped", `func last(p mut P) Option[&string] { return p.3.pop().unwrap() }
func f() Option[&string] { s := str(); p := mk(s); p.3.append(Some(s)); return last(p) }
func main() { fmt.Println(f(), str()) }`,
		`cannot return a reference to local variable "s"`},

	// A call stores what it is given.
	{"store", `func reset(p mut P, s string) { p.0 = Some(s) }
func main() { p := mk("x"); { s := str(); reset(p, s) }; fmt.Println(p.0, str()) }`,
		`"s" does not live long enough: "p" still refers to it after it is gone`},
	{"store_changed", `func reset(p mut P, s string) { p.0 = Some(s) }
func main() { p := mk("x"); s := str(); reset(p, s); s += "x"; fmt.Println(p.0) }`,
		`cannot change "s" while "p" still refers to it`},
	{"store_contents", `func take(p mut P, q P) { p.0 = q.0 }
func main() { p := mk("x"); { s := str(); q := mk(s); take(p, q) }; fmt.Println(p.0, str()) }`,
		`"s" does not live long enough: "p" still refers to it after it is gone`},
	{"store_buffer", `func take(p mut P, q P) { p.0 = Some(q.2) }
func main() { p := mk("x"); q := mk("y"); take(p, q); q.2 = str(); fmt.Println(p.0) }`,
		`cannot change "q" while "p" still refers to it`},
	{"store_in_list", `func add(ts mut []Option[&string], s string) { ts.append(Some(s)) }
func main() { ts := []Option[&string]{}; { s := str(); add(ts, s) }; fmt.Println(ts, str()) }`,
		`"s" does not live long enough: "ts" still refers to it after it is gone`},
	{"store_recursion", `func f(p mut P, s string, n int) { if n > 0 { g(s, p, n) } }
func g(s string, p mut P, n int) { if n == 1 { p.0 = Some(s) } else { f(p, s, n - 1) } }
func main() { p := mk("x"); { s := str(); f(p, s, 3) }; fmt.Println(p.0, str()) }`,
		`"s" does not live long enough: "p" still refers to it after it is gone`},
	{"store_swap", `func sw(p mut P, q mut P) { swap(p, q) }
func main() { p := mk("x"); { s := str(); q := mk(s); sw(p, q) }; fmt.Println(p.0) }`,
		`"s" does not live long enough: "p" still refers to it after it is gone`},
	{"store_local", `func bad(p mut P) { s := str(); p.0 = Some(s) }
func main() { p := mk("x"); bad(p); fmt.Println(p.0) }`,
		`cannot store a borrowed value through "p", which outlives this function`},
	{"store_owned", `func bad(p mut P, s own string) { p.0 = Some(s) }
func main() { p := mk("x"); bad(p, str()); fmt.Println(p.0) }`,
		`cannot store a borrowed value through "p", which outlives this function`},
	{"store_itself", `func link(p mut P) { p.0 = Some(p.2) }
func main() { p := mk("x"); link(p); q := p; q.2 = str(); fmt.Println(q.0) }`,
		`cannot store a borrowed value through "p", which outlives this function`},

	// Later, or by a function that isn't known.
	{"task", `func reset(p mut P, s string) { p.0 = Some(s) }
func main() { p := mk("x"); { s := str(); scope { go reset(p, s) } }; fmt.Println(p.0, str()) }`,
		`"s" does not live long enough: "p" still refers to it after it is gone`},
	{"deferred", `func reset(p mut P, s string) { p.0 = Some(s) }
func g(p mut P) { s := str(); defer reset(p, s) }
func main() { p := mk("x"); g(p); fmt.Println(p.0) }`,
		`cannot store a borrowed value through "p", which outlives this function`},
	{"func_value", `func reset(p mut P, s string) { p.0 = Some(s) }
func main() { p := mk("x"); f := reset; { s := str(); f(p, s) }; fmt.Println(p.0, str()) }`,
		`"s" does not live long enough: "p" still refers to it after it is gone`},
	{"func_value_result", `func key(p P) &string { return p.2 }
func main() { p := mk("x"); f := key; k := f(p); p.2 = str(); fmt.Println(k) }`,
		`cannot change "p" while "k" still refers to it`},
	{"func_argument", `func ap(f func(mut P, string), p mut P, s string) { f(p, s) }
func main() { p := mk("x"); s := str(); ap(func(q, t) { q.0 = Some(t) }, p, s); s += "x"; fmt.Println(p.0) }`,
		`cannot change "s" while "p" still refers to it`},
	{"interface", `type R interface { fill(p mut P, s string) }
type A struct { n int }
func (a A) fill(p mut P, s string) { p.0 = Some(s) }
func main() { rs := []R{A{n: 1}}; p := mk("x"); { s := str(); rs[0].fill(p, s) }; fmt.Println(p.0, str()) }`,
		`"s" does not live long enough: "p" still refers to it after it is gone`},
	{"interface_result", `type R interface { get(s string) &string }
type A struct { b string }
func (a A) get(s string) &string { return a.b }
func main() { rs := []R{A{b: str()}}; k := rs[0].get("x"); rs.clear(); fmt.Println(k) }`,
		`cannot change "rs" while "k" still refers to it`},
	{"closure", `func reset(p mut P, s string) { p.0 = Some(s) }
func main() { p := mk("x"); f := func(s string) { reset(p, s) }; { s := str(); f(s) }; fmt.Println(p.0) }`,
		`cannot store a borrowed value into a captured variable, which outlives this function`},
	{"changed_capture_copied", `func main() { xs := []string{str()}; f := func(g bool) &string { if g { xs = []string{str()} }; return xs[0] }
	h := [](&func(bool) &string, int){(f, 1)}; k := h.clone(); a := h[0].0(false); b := k[0].0(true); fmt.Println(a, b) }`,
		`cannot use "h" while "k" has exclusive access to it`},
	{"changed_capture", `func ap(f func(bool) &string, g bool) &string { return f(g) }
func main() { xs := []string{str()}; f := func(g bool) &string { if g { xs = []string{str()} }; return xs[0] }; a := ap(f, false); b := ap(f, true); fmt.Println(a, b) }`,
		`cannot use "f" while "a" has exclusive access to it`},

	// What is stored in an argument is there after the call.
	{"stored_then_cleared", `func g(p mut P, xs mut []string) { p.0 = Some(xs[0]); xs.clear() }
func main() { p := mk("x"); xs := []string{str()}; g(p, xs); fmt.Println(text(p.0), str()) }`,
		`cannot change "xs" while "p" still refers to it`},
	{"stored_then_changed", `func g(p mut P, s mut string) { p.0 = Some(s); s += str() }
func main() { p := mk("x"); s := str(); g(p, s); fmt.Println(text(p.0), str()) }`,
		`cannot change "s" while "p" still refers to it`},
	{"stored_part_then_changed", `func g(p mut P, q mut P) { p.0 = Some(q.2); q.2 = str() }
func main() { p := mk("x"); q := mk("y"); g(p, q); fmt.Println(text(p.0), str()) }`,
		`cannot change "q" while "p" still refers to it`},
	{"stored_by_a_call_then_changed", `func set(p mut P, s string) { p.0 = Some(s) }
func g(p mut P, s mut string) { set(p, s); s += str() }
func main() { p := mk("x"); s := str(); g(p, s); fmt.Println(text(p.0), str()) }`,
		`cannot change "s" while "p" still refers to it`},
	{"stored_whole_then_changed", `func g(a mut Option[&string], b mut string) { a = Some(b); b = "new" }
func main() { a := Some(""[:]); s := str(); g(a, s); fmt.Println(text(a), str()) }`,
		`cannot change "b" while "a" still refers to it`},
	{"stored_then_deferred", `func empty(s mut string) { s = str() }
func g(p mut P, s mut string) { p.0 = Some(s); defer empty(s) }
func main() { p := mk("x"); s := str(); g(p, s); fmt.Println(text(p.0), str()) }`,
		`cannot change "s" while "p" still refers to it`},
	{"stored_in_a_closure", `func main() { p := mk("x"); s := str()
	g := func(q mut P, t mut string) { q.0 = Some(t); t += str() }
	g(p, s); fmt.Println(text(p.0), str()) }`,
		`cannot change "t" while "q" still refers to it`},
	{"stored_in_a_loop", `func g(p mut P, s mut string) { for range 2 { s += "x"; p.0 = Some(s) } }
func main() { p := mk("x"); s := str(); g(p, s); fmt.Println(text(p.0), str()) }`,
		`cannot change "s" while "p" still refers to it`},

	// And it can be read back.
	{"read_back", `func id[T any](x T) &T { return x }
func f(p mut P, s string) &string { p.0 = Some(s); r := id(p); return text(r.0) }
func main() { p := mk("x"); k := ""[:]; { s := str(); k = f(p, s) }; fmt.Println(k, str()) }`,
		`"s" does not live long enough: "k" still refers to it after it is gone`},
	{"read_back_last", `func f(p mut P, s string) &string { p.3.append(Some(s)); if Some(t) := p.3.last() { return text(t) }; return "" }
func main() { p := mk("x"); k := ""[:]; { s := str(); k = f(p, s) }; fmt.Println(k, str()) }`,
		`"s" does not live long enough: "k" still refers to it after it is gone`},
	{"read_back_map", `func f(m mut map[string]Option[&string], s string) &string { m["a"] = Some(s); return text(m.get("a").unwrap()) }
func main() { k := ""[:]; { s := str(); m := map[string]Option[&string]{}; k = f(m, s) }; fmt.Println(k, str()) }`,
		`"s" does not live long enough: "k" still refers to it after it is gone`},

	// Through a &mut inside an argument, a window, or a func variable.
	{"stored_in_an_option", `func set(o own Option[&mut Option[&string]], s string) { if Some(t) := o { t = Some(s) } }
func main() { m := map[int]Option[&string]{1: None}; { s := str(); set(m.get_mut(1), s) }; fmt.Println(m[1].unwrap().unwrap(), str()) }`,
		`"s" does not live long enough: "m" still refers to it after it is gone`},
	{"stored_in_a_mut_option", `func set(o mut Option[&mut Option[&string]], s string) { if Some(t) := o { t = Some(s) } }
func main() { m := map[int]Option[&string]{1: None}; { s := str(); g := m.get_mut(1); set(g, s) }; fmt.Println(m[1].unwrap().unwrap(), str()) }`,
		`"s" does not live long enough: "m" still refers to it after it is gone`},
	{"stored_in_an_option_by_a_task", `func set(o own Option[&mut Option[&string]], s string) { if Some(t) := o { t = Some(s) } }
func main() { m := map[int]Option[&string]{1: None}; { s := str(); scope { go set(m.get_mut(1), s) } }; fmt.Println(m[1].unwrap().unwrap(), str()) }`,
		`"s" does not live long enough: "m" still refers to it after it is gone`},
	{"stored_in_an_option_by_a_closure", `func main() { m := map[int]Option[&string]{1: None}
	f := func(o own Option[&mut Option[&string]], s string) { if Some(t) := o { t = Some(s) } }
	{ s := str(); f(m.get_mut(1), s) }; fmt.Println(m[1].unwrap().unwrap(), str()) }`,
		`"s" does not live long enough: "m" still refers to it after it is gone`},
	{"stored_in_a_window", `func fill(w mut []Option[&string], s string) { w[0] = Some(s) }
func main() { xs := []Option[&string]{None, None}; { s := str(); fill(xs[0:1], s) }; fmt.Println(xs[0].unwrap(), str()) }`,
		`"s" does not live long enough: "xs" still refers to it after it is gone`},
	{"stored_in_chunks", `func fill(xs mut []Option[&string], s string) { for w := range xs.chunks_mut(1) { w[0] = Some(s) } }
func main() { xs := []Option[&string]{None, None}; { s := str(); fill(xs, s) }; fmt.Println(xs[0].unwrap(), str()) }`,
		`"s" does not live long enough: "xs" still refers to it after it is gone`},
	{"stored_in_a_window_of_a_parameter", `func fill(w mut []Option[&string], s string) { w[0] = Some(s) }
func f(xs mut []Option[&string], s string) { fill(xs[0:1], s) }
func main() { xs := []Option[&string]{None, None}; { s := str(); f(xs, s) }; fmt.Println(xs[0].unwrap(), str()) }`,
		`"s" does not live long enough: "xs" still refers to it after it is gone`},
	{"swapped_funcs", `func sw(a mut func() int, b mut func() int) { swap(a, b) }
func main() { f := func() int { return 1 }; { s := str(); g := func() int { return len(s) + int(s[0]) }; sw(f, g) }; t := str(); fmt.Println(f(), t) }`,
		`"this value" does not live long enough: "f" still refers to it after it is gone`},
	{"closure_into_a_parameter", `func g(a mut func() int, s string) { a = func() int { return len(s) } }
func main() { f := func() int { return 1 }; { s := str(); g(f, s) }; fmt.Println(f(), str()) }`,
		`cannot store a borrowed value through "a", which outlives this function`},

	// Through a &mut that is in an argument, or was put there.
	{"stored_beside", `func put(o own (&mut Option[&string], &string)) { o.0 = Some(o.1) }
func main() { b := Some(""[:]); { s := str(); put((b, s)) }; fmt.Println(text(b), str()) }`,
		`cannot store a borrowed value through "o", which outlives this function`},
	{"stored_beside_by_a_closure", `func main() { b := Some(""[:])
	put := func(o own (&mut Option[&string], &string)) { o.0 = Some(o.1) }
	{ s := str(); put((b, s)) }; fmt.Println(text(b), str()) }`,
		`cannot store a borrowed value through "o", which outlives this function`},
	{"stored_a_sibling", `func set(o mut Option[&mut Option[&string]], s string) { if Some(t) := o { t = Some(s) } }
func main() { q := (map[int]Option[&string]{1: None}, str()); o := q.0.get_mut(1); set(o, q.1); q.1 = str(); fmt.Println(q.0[1].unwrap().unwrap(), str()) }`,
		`"q" can't hold a borrow of itself`},
	{"stored_a_sibling_taken_apart", `func ref(t mut Option[&string]) &mut Option[&string] { return t }
func pair(p mut (Option[&string], string)) (Option[&mut Option[&string]], &string) { return (Some(ref(p.0)), p.1) }
func set(o own Option[&mut Option[&string]], s string) { if Some(t) := o { t = Some(s) } }
func main() { p := (Some(""[:]), str()); (a, b) := pair(p); set(a, b); p.1 = str(); fmt.Println(text(p.0), str()) }`,
		`"p" can't hold a borrow of itself`},
	{"window_beside", `func main() { xs := []Option[&string]{None, None}; s := str(); l, _ := xs.split_at_mut(1); t := (l, Some(s[:])); k := t.1; s = str(); fmt.Println(text(k), str()) }`,
		`cannot change "s" while "k" still refers to it`},
	{"window_beside_by_a_call", `func pr[A any, B any](a own A, b own B) (A, B) { return (a, b) }
func main() { xs := []Option[&string]{None, None}; s := str(); l, _ := xs.split_at_mut(1); t := pr(l, Some(s[:])); k := t.1; s = str(); fmt.Println(text(k), str()) }`,
		`cannot change "s" while "k" still refers to it`},
	{"window_replaced_by_a_call", `func set[T any](a mut T, b own T) { a = b }
func main() { xs := []Option[&string]{None, None}; ys := []Option[&string]{None, None}; s := str(); { a, _ := xs.split_at_mut(1); b, _ := ys.split_at_mut(1); set(a, b); a[0] = Some(s) }; s = str(); fmt.Println(ys) }`,
		`cannot change "s" while "ys" still refers to it`},
	{"chunks_from_a_call", `func id[T any](a own T) T { return a }
func main() { xs := []Option[&string]{None, None}; s := str(); { c := id(xs.chunks_mut(1)); for w := range c { w[0] = Some(s) } }; s = str(); fmt.Println(xs) }`,
		`cannot change "s" while "xs" still refers to it`},
	{"chunks_replaced_by_a_call", `func set[T any](a mut T, b own T) { a = b }
func main() { xs := []Option[&string]{None, None}; ys := []Option[&string]{None, None}; s := str(); { a := xs.chunks_mut(1); b := ys.chunks_mut(1); set(a, b); for w := range a { w[0] = Some(s) } }; s = str(); fmt.Println(ys) }`,
		`cannot change "s" while "ys" still refers to it`},
	{"taken_from_beside_a_window", `func main() { xs := []Option[&string]{None, None}; s := str(); l, _ := xs.split_at_mut(1); t := (l, Some(s[:])); k := replace(t.1, None); s = str(); fmt.Println(k, str()) }`,
		`cannot change "s" while "k" still refers to it`},
	{"text_beside_a_window", `func main() { xs := []Option[&string]{None, None}; s := str(); l, _ := xs.split_at_mut(1); t := (l, s[:]); k := t.1; s = str(); fmt.Println(k, str()) }`,
		`cannot change "s" while "k" still refers to it`},
	{"interface_receiver", `type W interface { put(xs mut []Option[&string]) }
type A struct { t string }
func (a A) put(xs mut []Option[&string]) { xs[0] = Some(a.t) }
func main() { xs := []Option[&string]{None}; var w W = A{str()}; w.put(xs); w = A{"b"}; fmt.Println(xs) }`,
		`cannot change "w" while "xs" still refers to it`},
	{"windows_swapped", `func main() { xs := []Option[&string]{None, None}; ys := []Option[&string]{None, None}
	{ s := str(); a, _ := xs.split_at_mut(1); b, _ := ys.split_at_mut(1); swap(a, b); a[0] = Some(s) }; fmt.Println(xs, ys, str()) }`,
		`"s" does not live long enough: "xs" still refers to it after it is gone`},
	{"assigned_whole", `func main() { a := str(); var q (Option[&string], Option[&Option[&string]]) = (Some(a), None)
	t := q; t.1 = Some(q.0); q = t; k := q; { u := str(); k = replace(q, (Some(u), None)) }; fmt.Println(k, str()) }`,
		`"q" can't hold a borrow of itself`},
	{"stored_behind_a_stored_mut", `func ref(t mut Option[&string]) &mut Option[&string] { return t }
func f(x mut (&mut Option[&string], int), y mut Option[&string], s string) { x = (ref(y), 1); x.0 = Some(s) }
func main() { a := Some(""[:]); b := Some(""[:]); { s := str(); o := (ref(a), 1); f(o, b, s) }; fmt.Println(text(b), str()) }`,
		`"s" does not live long enough: "b" still refers to it after it is gone`},
	{"stored_behind_a_swapped_mut", `func ref(t mut Option[&string]) &mut Option[&string] { return t }
func set(x mut Option[&mut Option[&string]], s string) { if Some(t) := x { t = Some(s) } }
func f(x mut Option[&mut Option[&string]], y mut Option[&mut Option[&string]], s string) { swap(x, y); set(x, s) }
func main() { a := Some(""[:]); b := Some(""[:]); { s := str(); var o Option[&mut Option[&string]] = Some(ref(a)); var q Option[&mut Option[&string]] = Some(ref(b)); f(o, q, s) }; fmt.Println(text(b), str()) }`,
		`"s" does not live long enough: "b" still refers to it after it is gone`},
	{"stored_in_what_it_borrows", `func ref(t mut (Option[&string], string)) &mut (Option[&string], string) { return t }
func g(o own Option[&mut (Option[&string], string)]) { if Some(t) := o { t.0 = Some(t.1) } }
func main() { x := (Some(""[:]), str()); g(Some(ref(x))); y := x; y.1 = str(); fmt.Println(text(y.0), str()) }`,
		`cannot store a borrowed value through "o", which outlives this function`},
	{"stored_behind_a_stored_mut_by_calls", `func ref(t mut Option[&string]) &mut Option[&string] { return t }
func link(x mut (&mut Option[&string], int), y mut Option[&string]) { x = (ref(y), 1) }
func set(x mut (&mut Option[&string], int), s string) { x.0 = Some(s) }
func f(x mut (&mut Option[&string], int), y mut Option[&string], s string) { link(x, y); set(x, s) }
func main() { a := Some(""[:]); b := Some(""[:]); { s := str(); o := (ref(a), 1); f(o, b, s) }; fmt.Println(text(b), str()) }`,
		`"s" does not live long enough: "b" still refers to it after it is gone`},

	// Copies and what a func gives back.
	{"copied_list", `func main() { k := []Option[&string]{}; { s := str(); ts := []Option[&string]{Some(s)}; k = ts.clone() }; fmt.Println(k[0].unwrap(), str()) }`,
		`"s" does not live long enough: "k" still refers to it after it is gone`},
	{"copied_array", `func main() { k := [1][]Option[&string]{}; { s := str(); ts := [1][]Option[&string]{[]Option[&string]{Some(s)}}; k = ts.clone() }; fmt.Println(k[0][0].unwrap(), str()) }`,
		`"s" does not live long enough: "k" still refers to it after it is gone`},
	{"copied_tuple", `func main() { k := mk(""); { s := str(); p := mk(s); p.3.append(Some(s)); k = p.clone() }; fmt.Println(k.3[0].unwrap(), str()) }`,
		`"s" does not live long enough: "k" still refers to it after it is gone`},
	{"folded", `func main() { xs := []string{str()}; none := Some(""[:]); k := xs.fold(none, func(a, x) => Some(x)); xs.clear(); fmt.Println(k.unwrap(), str()) }`,
		`cannot change "xs" while "k" still refers to it`},
}

func TestLendMistakes(t *testing.T) {
	dir := t.TempDir()
	for _, m := range lendMistakes {
		firstError(t, dir, m.name, "package main\n\nimport \"fmt\"\n"+lendDecls+m.src+"\n", m.want)
	}
}

// firstError checks that src is refused, with want at the start of the first
// error.
func firstError(t *testing.T, dir, name, src, want string) {
	t.Helper()
	file := filepath.Join(dir, name+".alloy")
	if err := os.WriteFile(file, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	err := driver.Check(driver.Options{Input: file, Stdout: &out, Stderr: &out})
	_, first, _ := strings.Cut(out.String(), ": error: ")
	if err == nil || !strings.HasPrefix(first, want) {
		t.Errorf("%s: want %q first, got %v\n%s", name, want, err, out.String())
	}
}
