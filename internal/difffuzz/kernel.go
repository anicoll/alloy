package main

import (
	"fmt"
	"strings"
)

// Kernels aim at the optimiser: loops over lists and lists of lists with
// offset indices and row headers, helpers that change lengths, interface
// values, variadics and closures that own what they captured. A kernel is
// valid in both languages; only mut parameters and calls through them differ.

const kernelShared = `
func sumv(first int, rest ...int) int {
	t := first
	for i, x := range rest {
		t = t*31 + x + i
	}
	return t
}
`

const kernelAlloy = `
type Shape interface {
	Area(k int) int
	mut Grow(d int)
}

type Sq struct {
	side int
}

type Rc struct {
	w int
	tags []int
}

func (s Sq) Area(k int) int {
	return s.side * s.side + k
}

func (s mut Sq) Grow(d int) {
	s.side += d
}

func (r Rc) Area(k int) int {
	return sumv(r.w, r.tags...) + k
}

func (r mut Rc) Grow(d int) {
	r.tags = append(r.tags, d)
	r.w ^= d
}

func area(s Shape, k int) int {
	return s.Area(k)
}

func grow(s mut Shape, d int) {
	s.Grow(d)
}

func poke(xs mut []int, i int, v int) {
	if i >= 0 && i < len(xs) {
		xs[i] += v
	}
}

func push(xs mut []int, v int) {
	if len(xs) < 40 {
		xs = append(xs, v)
	}
}

func shed(xs mut []int, keep int) {
	if len(xs) > keep {
		_ = xs.pop()
	}
}

func reset(xs mut []int, n int) {
	xs = make([]int, n)
}

func rowPush(m mut [][]int, i int, v int) {
	if len(m) > 0 {
		j := int(uint(i) % uint(len(m)))
		if len(m[j]) < 30 {
			m[j].append(v)
		}
	}
}

func reseat(m mut [][]int, i int, n int) {
	if len(m) > 0 {
		m[int(uint(i) % uint(len(m)))] = make([]int, n)
	}
}
`

const kernelGo = `
type Shape interface {
	Area(k int) int
	Grow(d int)
}

type Sq struct {
	side int
}

type Rc struct {
	w int
	tags []int
}

func (s *Sq) Area(k int) int { return s.side*s.side + k }

func (s *Sq) Grow(d int) { s.side += d }

func (r *Rc) Area(k int) int { return sumv(r.w, r.tags...) + k }

func (r *Rc) Grow(d int) {
	r.tags = append(r.tags, d)
	r.w ^= d
}

func area(s Shape, k int) int { return s.Area(k) }

func grow(s Shape, d int) { s.Grow(d) }

func poke(xs *[]int, i int, v int) {
	if i >= 0 && i < len(*xs) {
		(*xs)[i] += v
	}
}

func push(xs *[]int, v int) {
	if len(*xs) < 40 {
		*xs = append(*xs, v)
	}
}

func shed(xs *[]int, keep int) {
	if len(*xs) > keep {
		*xs = (*xs)[:len(*xs)-1]
	}
}

func reset(xs *[]int, n int) { *xs = make([]int, n) }

func rowPush(m *[][]int, i int, v int) {
	if len(*m) > 0 {
		j := int(uint(i) % uint(len(*m)))
		if len((*m)[j]) < 30 {
			(*m)[j] = append((*m)[j], v)
		}
	}
}

func reseat(m *[][]int, i int, n int) {
	if len(*m) > 0 {
		(*m)[int(uint(i)%uint(len(*m)))] = make([]int, n)
	}
}
`

// kern writes one kernel. risky lets it go out of range, which must panic in
// the same place in both.
type kern struct {
	g     *Gen
	risky bool
	depth int
	idx   []string // loop indices in scope
}

func (k *kern) r(n int) int { return k.g.r.Intn(n) }

// call writes a call whose first argument is a mut parameter.
func mutCall(f, x, rest string) *Node {
	return n(f+"("+x+rest+")", f+"(&"+x+rest+")")
}

// access reads or writes xs[i+off] so that it is in range, unless risky.
func (k *kern) access(xs, i string, body func(e string) *Node) *Node {
	off := k.r(5) - 2
	e := i
	if off > 0 {
		e = fmt.Sprintf("%s+%d", i, off)
	} else if off < 0 {
		e = fmt.Sprintf("%s-%d", i, -off)
	}
	if k.risky && k.g.pct(6) {
		return body(e)
	}
	cond := fmt.Sprintf("%s >= 0 && %s < len(%s)", e, e, xs)
	switch k.r(3) {
	case 0:
		cond = fmt.Sprintf("uint(%s) < uint(len(%s))", e, xs)
	case 1:
		if off <= 0 {
			cond = fmt.Sprintf("%s < len(%s) && %s >= %d", i, xs, i, -off)
		} else {
			cond = fmt.Sprintf("%s >= 0 && %s < len(%s)-%d", i, i, xs, off)
		}
	}
	return s("if "+cond+" {\n$0\n}", body(e))
}

func (k *kern) list() string { return pick(k.g, []string{"a", "b"}) }

func (k *kern) value() string {
	i := "1"
	if len(k.idx) > 0 {
		i = pick(k.g, k.idx)
	}
	switch k.r(6) {
	case 0:
		return i
	case 1:
		return fmt.Sprintf("acc+%s", i)
	case 2:
		return fmt.Sprintf("len(%s)*%d", k.list(), 1+k.r(5))
	case 3:
		return fmt.Sprintf("%s*%s-%d", i, i, k.r(9))
	case 4:
		return "len(m)"
	}
	return fmt.Sprint(k.r(50) - 10)
}

func (k *kern) index() string {
	if len(k.idx) == 0 || k.g.pct(8) {
		return "n" // a literal index would be a constant to Go
	}
	return pick(k.g, k.idx)
}

func (k *kern) stmt() *Node {
	a, i := k.list(), k.index()
	switch k.r(18) {
	case 0, 1:
		return k.access(a, i, func(e string) *Node { return sf("acc = acc*7 + %s[%s]", a, e) })
	case 2, 3:
		return k.access(a, i, func(e string) *Node { return sf("%s[%s] %s %s", a, e, pick(k.g, []string{"=", "+=", "^="}), k.value()) })
	case 4:
		b := k.list()
		j := k.index()
		return k.access(a, i, func(e string) *Node {
			return k.access(b, j, func(f string) *Node { return sf("%s[%s] += %s[%s]", a, e, b, f) })
		})
	case 5:
		return mutCall("poke", a, ", "+i+", "+k.value())
	case 6:
		return mutCall("push", a, ", "+k.value())
	case 7:
		return mutCall("shed", a, fmt.Sprintf(", %d", k.r(6)))
	case 8:
		if k.g.pct(30) {
			return mutCall("reset", a, fmt.Sprintf(", %d", k.r(12)))
		}
		return sf("fmt.Println(%q, %s, acc)", "at", i)
	case 9:
		// A row header read while nothing changes the matrix.
		return k.access("m", i, func(e string) *Node {
			j := k.g.name("j")
			body := fmt.Sprintf("row := m[%s]\nfor %s := %d; %s < len(row)%s; %s++ {\n", e, j, k.r(2), j, k.slack(), j)
			k.idx = append(k.idx, j)
			inner := k.access("row", j, func(f string) *Node { return sf("acc = acc*3 + row[%s]", f) })
			other := k.access(a, j, func(f string) *Node { return sf("%s[%s] += acc & 15", a, f) })
			k.idx = k.idx[:len(k.idx)-1]
			return s(body+"$0\n$1\n}", inner, other)
		})
	case 10:
		j := k.index()
		return k.access("m", i, func(e string) *Node {
			return k.access("m["+e+"]", j, func(f string) *Node {
				return sf("m[%s][%s] %s %s", e, f, pick(k.g, []string{"=", "+="}), k.value())
			})
		})
	case 11:
		if k.g.pct(50) {
			return mutCall("rowPush", "m", ", "+i+", "+k.value())
		}
		return mutCall("reseat", "m", fmt.Sprintf(", %s, %d", i, k.r(8)))
	case 12:
		switch k.r(3) {
		case 0:
			return sf("mp[%s&7] += %s", i, k.value())
		case 1:
			return n(fmt.Sprintf("_ = mp.remove((%s+1)&7)", i), fmt.Sprintf("delete(mp, (%s+1)&7)", i))
		}
		return n(fmt.Sprintf("acc += mp.get_or(%s&7, len(mp))", i), fmt.Sprintf("acc += getOr(mp, %s&7, len(mp))", i))
	case 13:
		if k.depth < 3 && !k.risky {
			return sf("defer fmt.Println(\"d\", %s, acc, len(%s))", i, a)
		}
	case 14:
		if k.g.pct(50) {
			return sf("acc += sumv(%s, %s...) %% 1009", i, a)
		}
		return sf("acc += sumv(%s, %s, len(%s)) %% 1009", i, k.value(), a)
	case 15:
		if len(k.idx) > 0 && k.g.pct(60) {
			// Change the index inside the body.
			return sf("%s += %d", pick(k.g, k.idx), k.r(3))
		}
		return sf("acc %%= %d", 1000003+k.r(100))
	case 16:
		cond := pick(k.g, []string{"acc&1 == 0", "len(" + a + ") > " + i, i + "%3 == 0", i + " > 2"})
		return s("if "+cond+" {\n$0\n} else {\n$1\n}", k.body(1+k.r(2)), k.body(1))
	}
	if k.depth < 3 {
		return k.loop()
	}
	return sf("acc += len(%s)", a)
}

// slack is added to a bound that is guarded inside the loop anyway.
func (k *kern) slack() string {
	switch k.r(6) {
	case 0:
		return fmt.Sprintf("-%d", 1+k.r(3))
	case 1:
		return fmt.Sprintf("+%d", 1+k.r(2))
	}
	return ""
}

func (k *kern) body(count int) *Node {
	b := block()
	for ; count > 0; count-- {
		b.add(k.stmt())
	}
	return b
}

func (k *kern) loop() *Node {
	i := k.g.name("i")
	k.depth++
	defer func() { k.depth-- }()
	a := k.list()
	bound := pick(k.g, []string{"len(" + a + ")", "len(" + a + ")", "n", "len(m)", fmt.Sprint(3 + k.r(12))})
	bound += k.slack()
	cmp := "<"
	if k.g.pct(15) {
		cmp = "<="
	}
	head := fmt.Sprintf("for %s := %d; %s %s %s; %s++ {", i, k.r(3), i, cmp, bound, i)
	switch {
	case k.g.pct(12):
		head = fmt.Sprintf("for %s := %s - 1; %s >= %d; %s-- {", i, bound, i, k.r(3), i)
		// Raising a falling index could loop forever.
		head = strings.Replace(head, "- 1;", "- 1 - 0;", 1)
	case k.g.pct(10):
		head = fmt.Sprintf("for %s := range %s {\n_ = %s", i, bound, i)
	}
	falling := strings.Contains(head, "--")
	if !falling {
		k.idx = append(k.idx, i)
		defer func() { k.idx = k.idx[:len(k.idx)-1] }()
	}
	body := k.body(1 + k.r(4))
	if falling {
		k.idx = append(k.idx, i)
		xs := k.list()
		x := k.access(xs, i, func(e string) *Node { return sf("acc = acc*5 + %s[%s]", xs, e) })
		body.add(x)
		k.idx = k.idx[:len(k.idx)-1]
	}
	return s(head+"\n$0}", body)
}

// iface exercises interface values and closures that own their captures.
func (k *kern) extras(b *Node) {
	b.add(n("sh := []Shape{Sq{side: 2}, Rc{w: 3, tags: []int{1}}, Sq{side: 5}}",
		"sh := []Shape{&Sq{side: 2}, &Rc{w: 3, tags: []int{1}}, &Sq{side: 5}}"))
	if k.g.pct(50) {
		b.add(n("sh = append(sh, Rc{w: acc & 63, tags: []int{}})", "sh = append(sh, &Rc{w: acc & 63, tags: []int{}})"))
	}
	for c := 1 + k.r(3); c > 0; c-- {
		i := k.g.name("i")
		var inner *Node
		switch k.r(3) {
		case 0:
			inner = sf("sh[%s %% len(sh)].Grow(%s)", i, i)
		case 1:
			inner = n(fmt.Sprintf("grow(sh[(%s+%d) %% len(sh)], acc & 7)", i, k.r(4)), fmt.Sprintf("grow(sh[(%s+%d) %% len(sh)], acc & 7)", i, k.r(1)+0))
			inner.G = inner.A
		default:
			inner = sf("acc += area(sh[%s], %s) %% 1009", "len(sh)-1", i)
		}
		b.add(s(fmt.Sprintf("for %s := 0; %s < %d; %s++ {\n$0\nfor _, x := range sh {\nacc = acc*3 + x.Area(%s)\n}\nacc %%= 1000003\n}", i, i, 1+k.r(5), i, i), inner))
	}
	f := k.g.name("f")
	ys := k.g.name("ys")
	cnt := k.g.name("cnt")
	b.add(sf("%s := []int{acc & 31, %d, len(a)}\n%s := %d", ys, k.r(20), cnt, k.r(5)))
	body := fmt.Sprintf("if x >= 0 && x < len(%s) {\n%s[x] += %s\n}\n%s++\nif %s%%3 == 0 {\n%s = append(%s, x)\n}\nreturn sumv(%s, %s...) %% 1009", ys, ys, cnt, cnt, cnt, ys, ys, cnt, ys)
	b.add(n(f+" := own func(x int) int {\n"+body+"\n}", f+" := func(x int) int {\n"+body+"\n}"))
	i := k.g.name("i")
	b.add(sf("for %s := range %d {\nacc += %s(%s - 1)\nfmt.Println(acc, apply[int](%s, %s))\n}", i, 2+k.r(6), f, i, f, i))
}

func (g *Gen) kernel(name string, risky bool) *Node {
	k := &kern{g: g, risky: risky}
	b := block()
	rows := 1 + k.r(6)
	cols := 1 + k.r(7)
	ragged := "0"
	if g.pct(40) {
		ragged = "r%3"
	}
	b.add(sf("a := make([]int, %d)\nfor i := range len(a) {\na[i] = i*%d + 1\n}", 1+k.r(12), 1+k.r(9)))
	b.add(sf("b := make([]int, %d)\nfor i := range len(b) {\nb[i] = %d - i\n}", 1+k.r(12), k.r(30)))
	b.add(sf("m := [][]int{}\nfor r := range %d {\nrow := make([]int, %d+%s)\nfor c := range len(row) {\nrow[c] = r*10 + c\n}\nm = append(m, row)\n}", rows, cols, ragged))
	b.add(sf("mp := map[int]int{}\nn := %d\nacc := %d", k.r(12), k.r(100)))
	for c := 2 + k.r(3); c > 0; c-- {
		b.add(k.loop())
		if g.pct(40) {
			b.add(k.stmt())
		}
	}
	if !risky {
		k.extras(b)
	}
	b.add(s("fmt.Println(acc, n, a, b, m)\nfor q := range 8 {\n$0\n}", n("fmt.Print(mp.get_or(q, -1), \" \")", "fmt.Print(getOr(mp, q, -1), \" \")")))
	return s("func "+name+"() {\n$0}\n", b)
}
