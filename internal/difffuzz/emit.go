package main

import (
	"fmt"
	"sort"
	"strings"
)

const alloyRuntime = `
func lit[T any](v own T) T {
	return v
}

func tick[T any](id int, v own T) T {
	fmt.Println("tick", id, v)
	return v
}

func never() bool {
	return false
}

func prod[T number](x T, y T) T {
	return x * y
}

func nz[T number](v T) T {
	if v == 0 {
		return T(3)
	}
	return v
}

func wrap(i int, n int) int {
	return int(uint(i) % uint(n))
}

func lo(a int, n int) int {
	return wrap(a, n + 1)
}

func hi(a int, b int, n int) int {
	l := lo(a, n)
	return l + wrap(b, n - l + 1)
}

func at[T any](xs []T, i int, d T) T {
	if len(xs) == 0 {
		return d.clone()
	}
	return xs[wrap(i, len(xs))].clone()
}

func pickOf[T any](c bool, a T, b T) T {
	if c {
		return a.clone()
	}
	return b.clone()
}

func some[T any](v own T) Option[T] {
	return Some(v)
}

func none[T any]() Option[T] {
	return None
}

func good[T any](v own T) Result[T] {
	return Ok(v)
}

func fail[T any](id int, x int) Result[T] {
	return Err(errorf("e%d:%d", id, x))
}

func byteAt(s string, i int) byte {
	if len(s) == 0 {
		return 0
	}
	return s[wrap(i, len(s))]
}

func total[T number](xs []T) T {
	var t T
	for _, x := range xs {
		t += x
	}
	return t
}

func apply[T any](f func(T) T, x T) T {
	return f(x)
}

func adder[T ordered](k own T) func(T) T {
	return own func(x T) T {
		return x + k
	}
}
`

const goRuntime = `
type number interface {
	~int | ~int8 | ~int16 | ~int32 | ~int64 | ~uint | ~uint8 | ~uint16 | ~uint32 | ~uint64
}

type Opt[T any] struct {
	Ok bool
	V  T
}

func (o Opt[T]) String() string {
	if o.Ok {
		return fmt.Sprintf("Some(%v)", o.V)
	}
	return "None"
}

func (o Opt[T]) or(d T) T {
	if o.Ok {
		return o.V
	}
	return d
}

type Res[T any] struct {
	Ok bool
	V  T
	E  string
}

func (r Res[T]) String() string {
	if r.Ok {
		return fmt.Sprintf("Ok(%v)", r.V)
	}
	return "Err(" + r.E + ")"
}

func lit[T any](v T) T { return v }

func tick[T any](id int, v T) T {
	fmt.Println("tick", id, v)
	return v
}

func never() bool { return false }

func nz[T number](v T) T {
	if v == 0 {
		return T(3)
	}
	return v
}

func wrap(i int, n int) int { return int(uint(i) % uint(n)) }

func lo(a int, n int) int { return wrap(a, n+1) }

func hi(a int, b int, n int) int {
	l := lo(a, n)
	return l + wrap(b, n-l+1)
}

func at[T any](xs []T, i int, d T) T {
	if len(xs) == 0 {
		return d
	}
	return xs[wrap(i, len(xs))]
}

func pickOf[T any](c bool, a T, b T) T {
	if c {
		return a
	}
	return b
}

func some[T any](v T) Opt[T] { return Opt[T]{true, v} }

func none[T any]() Opt[T] { return Opt[T]{} }

func good[T any](v T) Res[T] { return Res[T]{Ok: true, V: v} }

func fail[T any](id int, x int) Res[T] { return Res[T]{E: fmt.Sprintf("e%d:%d", id, x)} }

func byteAt(s string, i int) byte {
	if len(s) == 0 {
		return 0
	}
	return s[wrap(i, len(s))]
}

func total[T number](xs []T) T {
	var t T
	for _, x := range xs {
		t += x
	}
	return t
}

func apply[T any](f func(T) T, x T) T { return f(x) }

func adder[T cmp.Ordered](k T) func(T) T {
	return func(x T) T { return x + k }
}

func pop[T any](xs *[]T) Opt[T] {
	n := len(*xs)
	if n == 0 {
		return Opt[T]{}
	}
	v := (*xs)[n-1]
	*xs = (*xs)[:n-1]
	return Opt[T]{true, v}
}

func remove[T any](xs *[]T, i int) T {
	v := (*xs)[i]
	*xs = append((*xs)[:i], (*xs)[i+1:]...)
	return v
}

func insert[T any](xs *[]T, i int, v T) {
	*xs = slices.Insert(*xs, i, v)
}

func truncate[T any](xs *[]T, n int) {
	if n < len(*xs) {
		*xs = (*xs)[:n]
	}
}

func swap[T any](xs []T, i, j int) { xs[i], xs[j] = xs[j], xs[i] }

func has[K comparable, V any](m map[K]V, k K) bool {
	_, ok := m[k]
	return ok
}

func getOr[K comparable, V any](m map[K]V, k K, d V) V {
	if v, ok := m[k]; ok {
		return v
	}
	return d
}

var _ = []any{math.Inf, strings.Join, slices.Reverse[[]int], os.Exit}
`

func f2iRuntime() (a, g string) {
	for _, t := range intTypes {
		lo, hi := "0.0", ""
		if t.Signed {
			lo = fmt.Sprintf("-%d.0", uint64(1)<<(t.Bits-1))
			hi = fmt.Sprintf("%d.0", uint64(1)<<(t.Bits-1))
		} else if t.Bits == 64 {
			hi = "18446744073709551616.0"
		} else {
			hi = fmt.Sprintf("%d.0", uint64(1)<<t.Bits)
		}
		body := fmt.Sprintf("func f2i_%s(f float64) %s {\n\tif f != f || f < %s || f >= %s {\n\t\treturn 7\n\t}\n\treturn %s(f)\n}\n\n", t.Name, t.Name, lo, hi, t.Name)
		a += body
		g += body
	}
	return
}

// closure adds the types that the helpers of m's types need.
func closure(m map[string]*Type, need func(*Type) bool) []*Type {
	var walk func(t *Type)
	walk = func(t *Type) {
		var kids []*Type
		if t.Elem != nil {
			kids = append(kids, t.Elem)
		}
		kids = append(kids, t.Fields...)
		for _, v := range t.Variants {
			kids = append(kids, v...)
		}
		for _, k := range kids {
			if need(k) && m[k.id()] == nil {
				m[k.id()] = k
				walk(k)
			}
		}
	}
	var keys []string
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		walk(m[k])
	}
	keys = keys[:0]
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]*Type, len(keys))
	for i, k := range keys {
		out[i] = m[k]
	}
	return out
}

func goClone(t *Type, x string) string {
	if t.shallow() {
		return x
	}
	return "clone_" + t.id() + "(" + x + ")"
}

func goCloneDecl(t *Type) string {
	var b strings.Builder
	fmt.Fprintf(&b, "func clone_%s(v %s) %s {\n", t.id(), t.g(), t.g())
	switch t.K {
	case List:
		fmt.Fprintf(&b, "out := make(%s, len(v))\nfor i := range v {\nout[i] = %s\n}\nreturn out\n", t.g(), goClone(t.Elem, "v[i]"))
	case Array:
		fmt.Fprintf(&b, "for i := range v {\nv[i] = %s\n}\nreturn v\n", goClone(t.Elem, "v[i]"))
	case Map:
		fmt.Fprintf(&b, "out := %s{}\nfor k, x := range v {\nout[k] = %s\n}\nreturn out\n", t.g(), goClone(t.Elem, "x"))
	case Struct:
		for i, f := range t.Fields {
			fmt.Fprintf(&b, "v.F%d = %s\n", i, goClone(f, fmt.Sprintf("v.F%d", i)))
		}
		b.WriteString("return v\n")
	case Enum:
		for i, v := range t.Variants {
			for j, f := range v {
				x := fmt.Sprintf("v.F%d_%d", i, j)
				if !f.shallow() {
					// Only the live variant's payload is set up.
					fmt.Fprintf(&b, "if v.tag == %d {\n%s = %s\n}\n", i, x, goClone(f, x))
				}
			}
		}
		b.WriteString("return v\n")
	case Option:
		fmt.Fprintf(&b, "v.V = %s\nreturn v\n", goClone(t.Elem, "v.V"))
	default:
		b.WriteString("return v\n")
	}
	b.WriteString("}\n\n")
	return b.String()
}

// dumpDecl prints a value that holds a map, whose order differs from Go's %v.
func dumpDecl(t *Type, gol bool) string {
	var b strings.Builder
	name := t.a()
	if gol {
		name = t.g()
	}
	fmt.Fprintf(&b, "func dump_%s(v %s) {\n", t.id(), name)
	part := func(e *Type, x string) string {
		if hasMap(e) {
			return "dump_" + e.id() + "(" + x + ")\n"
		}
		return "fmt.Print(" + x + ")\n"
	}
	switch t.K {
	case List, Array:
		b.WriteString("fmt.Print(\"[\")\nfor i := 0; i < len(v); i++ {\n")
		b.WriteString(part(t.Elem, "v[i]"))
		b.WriteString("fmt.Print(\";\")\n}\nfmt.Print(\"]\")\n")
	case Map:
		b.WriteString("fmt.Print(\"map[\", len(v), \":\")\n")
		for k := 0; k < 8; k++ {
			key := fmt.Sprint(k)
			if t.Key.K == String {
				key = keyName(k)
			}
			if gol {
				fmt.Fprintf(&b, "if x%d, ok := v[%s]; ok {\n", k, key)
			} else {
				fmt.Fprintf(&b, "if Some(x%d) := v[%s] {\n", k, key)
			}
			fmt.Fprintf(&b, "fmt.Print(\" k%d=\")\n%s}\n", k, part(t.Elem, fmt.Sprintf("x%d", k)))
		}
		b.WriteString("fmt.Print(\"]\")\n")
	case Struct:
		b.WriteString("fmt.Print(\"{\")\n")
		for i, f := range t.Fields {
			b.WriteString(part(f, fmt.Sprintf("v.F%d", i)))
			b.WriteString("fmt.Print(\" \")\n")
		}
		b.WriteString("fmt.Print(\"}\")\n")
	case Option:
		if gol {
			b.WriteString("if v.Ok {\nfmt.Print(\"Some \")\n" + part(t.Elem, "v.V") + "} else {\nfmt.Print(\"None\")\n}\n")
		} else {
			b.WriteString("match v {\nSome(x) => {\nfmt.Print(\"Some \")\n" + part(t.Elem, "x") + "}\nNone => fmt.Print(\"None\")\n}\n")
		}
	case Enum:
		if gol {
			b.WriteString("switch v.tag {\n")
		} else {
			b.WriteString("match v {\n")
		}
		for i, vr := range t.Variants {
			var xs []string
			body := fmt.Sprintf("fmt.Print(\"V%d\")\n", i)
			for j, f := range vr {
				x := fmt.Sprintf("x%d", j)
				xs = append(xs, x)
				if gol {
					x = fmt.Sprintf("v.F%d_%d", i, j)
				}
				body += "fmt.Print(\" \")\n" + part(f, x)
			}
			switch {
			case gol:
				fmt.Fprintf(&b, "case %d:\n%s", i, body)
			case len(xs) > 0:
				fmt.Fprintf(&b, "V%d(%s) => {\n%s}\n", i, strings.Join(xs, ", "), body)
			default:
				fmt.Fprintf(&b, "V%d => {\n%s}\n", i, body)
			}
		}
		b.WriteString("}\n")
	default:
		b.WriteString("fmt.Print(v)\n")
	}
	b.WriteString("}\n\n")
	return b.String()
}

func (g *Gen) typeDecls(gol bool) string {
	var b strings.Builder
	name := func(t *Type) string {
		if gol {
			return t.g()
		}
		return t.a()
	}
	for _, t := range g.structs {
		fmt.Fprintf(&b, "type %s struct {\n", t.Name)
		for i, f := range t.Fields {
			fmt.Fprintf(&b, "F%d %s\n", i, name(f))
		}
		b.WriteString("}\n\n")
	}
	for _, t := range g.enums {
		if !gol {
			fmt.Fprintf(&b, "type %s enum {\n", t.Name)
			for i, v := range t.Variants {
				var a []string
				for _, f := range v {
					a = append(a, f.a())
				}
				if len(a) > 0 {
					fmt.Fprintf(&b, "V%d(%s)\n", i, strings.Join(a, ", "))
				} else {
					fmt.Fprintf(&b, "V%d\n", i)
				}
			}
			b.WriteString("}\n\n")
			continue
		}
		fmt.Fprintf(&b, "type %s struct {\ntag int\n", t.Name)
		for i, v := range t.Variants {
			for j, f := range v {
				fmt.Fprintf(&b, "F%d_%d %s\n", i, j, f.g())
			}
		}
		b.WriteString("}\n\n")
		str := fmt.Sprintf("func (e %s) String() string {\nswitch e.tag {\n", t.Name)
		for i, v := range t.Variants {
			var ps, sets, verbs, xs []string
			for j, f := range v {
				ps = append(ps, fmt.Sprintf("a%d %s", j, f.g()))
				sets = append(sets, fmt.Sprintf("F%d_%d: a%d", i, j, j))
				verbs = append(verbs, "%v")
				xs = append(xs, fmt.Sprintf("e.F%d_%d", i, j))
			}
			fmt.Fprintf(&b, "func %s_V%d(%s) %s {\nreturn %s{%s}\n}\n\n", t.Name, i, strings.Join(ps, ", "), t.Name, t.Name, strings.Join(append([]string{fmt.Sprintf("tag: %d", i)}, sets...), ", "))
			if len(v) == 0 {
				str += fmt.Sprintf("case %d:\nreturn \"V%d\"\n", i, i)
			} else {
				str += fmt.Sprintf("case %d:\nreturn fmt.Sprintf(\"V%d(%s)\", %s)\n", i, i, strings.Join(verbs, ", "), strings.Join(xs, ", "))
			}
		}
		b.WriteString(str + "}\nreturn \"?\"\n}\n\n")
	}
	return b.String()
}

// Source renders the program in one of the two languages.
func (p *Program) Source(gol bool) string {
	g := p.g
	var b strings.Builder
	cloned := map[string]*Type{}
	for k, v := range g.cloned {
		cloned[k] = v
	}
	dumps := map[string]*Type{}
	for k, v := range g.dumps {
		dumps[k] = v
	}
	f2a, f2g := f2iRuntime()
	if gol {
		b.WriteString("package main\n\nimport (\n\"cmp\"\n\"fmt\"\n\"math\"\n\"os\"\n\"slices\"\n\"strings\"\n)\n\nvar _ = cmp.Compare[int]\n")
		b.WriteString(goRuntime + "\n" + f2g + kernelShared + tightShared + kernelGo)
	} else {
		b.WriteString("package main\n\nimport \"fmt\"\n" + alloyRuntime + "\n" + f2a + kernelShared + tightShared + kernelAlloy)
	}
	b.WriteString(g.typeDecls(gol))
	if gol {
		for _, t := range closure(cloned, func(t *Type) bool { return !t.shallow() }) {
			if !t.shallow() {
				b.WriteString(goCloneDecl(t))
			}
		}
	}
	for _, t := range closure(dumps, hasMap) {
		b.WriteString(dumpDecl(t, gol))
	}
	p.decls.print(&b, gol)
	b.WriteString("func main() {\n")
	p.main.print(&b, gol)
	p.probe.print(&b, gol)
	b.WriteString("\n}\n")
	return b.String()
}
