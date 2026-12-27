package main

import (
	"fmt"
	"math/rand"
	"slices"
	"strings"
)

const prelude = `package main

import "fmt"

type Rec struct {
	name string
	vals []int
}

type Noisy struct {
	id int
	v []int
}

func (n mut Noisy) drop() {
	fmt.Println("drop", n.id)
}

type E enum {
	A([]int)
	B(Rec)
	C
}

func always() bool {
	return true
}

func none_vec() Option[[]int] {
	return None
}

func sum(x []int) int {
	t := 0
	for i, v := range x {
		t += v * (i + 1)
	}
	return t
}

func show0(v []int) int {
	return sum(v) * 3 + len(v)
}

func show1(v [][]int) int {
	t := len(v)
	for _, x := range v {
		t = t * 7 + show0(x)
	}
	return t
}

func show2(v Rec) int {
	return len(v.name) * 1000 + show0(v.vals)
}

func show3(v []Rec) int {
	t := len(v)
	for _, x := range v {
		t = t * 7 + show2(x)
	}
	return t
}

func show4(v map[string][]int) int {
	t := len(v)
	for _, k := range []string{"a", "b", "c"} {
		t *= 5
		if Some(x) := v[k] {
			t += show0(x) + 1
		}
	}
	return t
}

func show5(v Option[[]int]) int {
	return match v {
		Some(x) => show0(x)
		None => -1
	}
}

func show6(v Noisy) int {
	return v.id * 100 + show0(v.v)
}

func show7(v []Noisy) int {
	t := len(v)
	for _, x := range v {
		t = t * 7 + show6(x)
	}
	return t
}

func show8(v []func() int) int {
	return len(v)
}

func show9(v E) int {
	return match v {
		A(x) => show0(x)
		B(r) => show2(r) + 1
		C => -2
	}
}

func show10(v string) int {
	return len(v)
}

func push_int(x mut []int, n int) {
	if len(x) < 10 {
		x.append(n)
	}
}

func swap_vecs(a mut []int, b mut []int) {
	t := replace(a, []int{})
	u := replace(b, t)
	a = u
}

func pick_vec(a []int, b []int, c bool) &[]int {
	if c {
		return a
	}
	return b
}

func view(o Option[&[]int]) int {
	if Some(v) := o {
		return show0(v)
	}
	return -1
}

func apply(f func() int) int {
	return f()
}

func run_int(f own func() int) int {
	return f()
}

func send_all(ch own chan []int, a own []int, b own []int) {
	ch <- a
	ch <- b
	close(ch)
}

func lock_push(m Mutex[[]int]) {
	m.with(func(x mut []int) {
		push_int(x, 1)
	})
}

func read_shared(s own shared[Rec]) int {
	return show2(s)
}

func drain(g own Gen[[]int]) int {
	n := 0
	for v := range g {
		n = n * 7 + show0(v)
	}
	return n
}

func gen_nest(v own [][]int) Gen[[]int] {
	return gen(own func(yield func(own []int) bool) {
		for _, x := range v {
			if !yield(x.clone()) {
				return
			}
		}
	})
}
`

// Program is one generated program with what it has to print.
type Program struct {
	Src   string
	Want  []string // without the drop lines
	Drops []string // sorted
}

func Generate(seed int64, funcs int) *Program {
	g := &G{r: rand.New(rand.NewSource(seed))}
	var b strings.Builder
	b.WriteString(prelude)
	b.WriteString(newerPrelude)
	b.WriteString(boxPrelude)
	b.WriteString(viewPrelude)
	for k := range nKinds {
		fmt.Fprintf(&b, "\nfunc consume%d(v own %s) int {\n\treturn show%d(v)\n}\n\nfunc through%d(v own %s) %s {\n\treturn v\n}\n",
			k, typeName[k], k, k, typeName[k], typeName[k])
	}
	var mains []action
	var calls strings.Builder
	for f := range funcs {
		g.vars, g.lines, g.depth, g.loopBase, g.budget = nil, nil, 0, 0, 30+g.r.Intn(40)
		var list []action
		for _, k := range []kind{kVec, kVec, kNest, kRec, kind(g.r.Intn(int(nKinds)))} {
			list = append(list, g.fresh(k))
		}
		for n := 8 + g.r.Intn(12); n > 0; n-- {
			if x := g.stmt(); x != nil {
				list = append(list, x)
			}
		}
		for _, v := range g.vars {
			if v.allows(read, 0) {
				list = append(list, g.printVar(v))
			}
		}
		fmt.Fprintf(&b, "\nfunc f%d() {\n%s\n}\n", f, strings.Join(g.lines, "\n"))
		fmt.Fprintf(&calls, "f%d()\n", f)
		mains = append(mains, func(m *machine) {
			m.env = map[*Var]any{}
			for _, x := range list {
				x(m)
			}
		})
	}
	fmt.Fprintf(&b, "\nfunc main() {\n%s}\n", calls.String())
	m := &machine{}
	for _, f := range mains {
		f(m)
	}
	slices.Sort(m.drops)
	return &Program{Src: b.String(), Want: m.out, Drops: m.drops}
}
