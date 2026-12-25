package parser

import (
	"math/rand"
	"reflect"
	"strings"
	"testing"

	"github.com/anicoll/alloy/lang/ast"
	"github.com/anicoll/alloy/lang/diag"
)

func parse(src string) (*ast.File, *diag.List) {
	d := &diag.List{}
	return ParseFile("t.alloy", []byte(src), d), d
}

func errText(d *diag.List) string {
	var sb strings.Builder
	d.Print(&sb)
	return sb.String()
}

// stripPos zeroes all positions so that trees can be compared.
func stripPos(v reflect.Value) {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if !v.IsNil() {
			stripPos(v.Elem())
		}
	case reflect.Slice:
		for i := 0; i < v.Len(); i++ {
			stripPos(v.Index(i))
		}
	case reflect.Struct:
		if v.Type() == reflect.TypeOf(ast.Pos{}) {
			v.SetZero()
			return
		}
		for i := 0; i < v.NumField(); i++ {
			stripPos(v.Field(i))
		}
	}
}

// roundTrip checks that the printed form parses to the same tree.
func roundTrip(t *testing.T, f *ast.File) {
	t.Helper()
	out := Print(f)
	g, d := parse(out)
	if d.HasErrors() {
		t.Fatalf("printed form does not parse:\n%s\n%s", out, errText(d))
	}
	if again := Print(g); again != out {
		t.Fatalf("print is not stable:\n%s\n---\n%s", out, again)
	}
	g.Path = f.Path
	stripPos(reflect.ValueOf(f))
	stripPos(reflect.ValueOf(g))
	if !reflect.DeepEqual(f, g) {
		t.Fatalf("trees differ after round trip:\n%s", out)
	}
}

// decls are top-level sources with their canonical form ("" = unchanged).
var decls = []struct{ src, want string }{
	{`import "strings"`, ""},
	{"import (\n\"os\"\n g \"./geometry\"\n)", "import \"os\"\n\nimport g \"./geometry\""},
	{"const limit = 100", ""},
	{"const (\n A = iota\n B\n C int = 5\n D\n E, F = 1, 2\n)", "const (\n\tA = iota\n\tB\n\tC int = 5\n\tD\n\tE, F = 1, 2\n)"},
	{"type User struct {\n Name string\n Age, Size int\n}", "type User struct {\n\tName string\n\tAge int\n\tSize int\n}"},
	{"type Shape enum { Circle(float64); Rect(float64, float64), Empty }", "type Shape enum {\n\tCircle(float64)\n\tRect(float64, float64)\n\tEmpty\n}"},
	{"type Stack[T any] struct{ items []T }", "type Stack[T any] struct {\n\titems []T\n}"},
	{"type A [4]int", ""},
	{"type A [N * 2]int", ""},
	{"type P[K, V comparable] struct {}", "type P[K comparable, V comparable] struct {}"},
	{"type W interface {\n Write(p []byte) Result[int]\n map(int)\n}", "type W interface {\n\tWrite(p []byte) Result[int]\n\tmap(int)\n}"},
	{"extern func getpid() int32", ""},
	{"func (s mut Stack[T]) Push(v own T) {}", "func (s mut Stack[T]) Push(v own T) {\n}"},
	{"func [T any] (s mut []T) append(v own T) {}", "func [T any] (s mut []T) append(v own T) {\n}"},
	{"func (o Option[T]) map[U any](f func(T) U) Option[U] {}", "func [U any] (o Option[T]) map(f func(T) U) Option[U] {\n}"},
	{"func Max[T ordered](a, b T) T {}", "func Max[T ordered](a T, b T) T {\n}"},
	{"func f(a, b mut int, c [4]int, d []T, e Stack[int], g pkg.T) (int, error) {}", "func f(a mut int, b mut int, c [4]int, d []T, e Stack[int], g pkg.T) (int, error) {\n}"},
	{"extern func f(func(A, mut B, own C) R, Stack[int], []int) Result[void]", ""},
	{"extern func f(a &int, b &mut []T, c *Node, d map[string][]int, e chan Task[T]) &User", ""},
}

// bodies are function bodies with their canonical form ("" = unchanged).
var bodies = []struct{ src, want string }{
	{"a, b := f()", ""},
	{"var a, b int = 1, 2", ""},
	{"var (\n a int\n b = 2\n)", "var a int\nvar b = 2"},
	{"x = a + b*c - (d-e)*f", "x = a + b * c - (d - e) * f"},
	{"x = a || b && c == d || !e", "x = a || b && c == d || !e"},
	{"x = a - (b - c) - d", ""},
	{"x = -(-a) + - -b + ^a &^ b", "x = -(-a) + -(-b) + ^a &^ b"},
	{"x += y << 2; y >>= 1; i++; i--", "x += y << 2\ny >>= 1\ni++\ni--"},
	{"a, b = b, a", ""},
	{"x.y.0.1 = t.0 + .5", ""},
	{"foo.\n bar()\n .baz()\n // c\n .map(f)", "foo.bar().baz().map(f)"},
	{"x := f()?.g()?\ny := 1", "x := f()?.g()?\ny := 1"},
	{"x := xs[1:2] + xs[:n] + xs[n:] + xs[:] + m[k]", ""},
	{"F[int](x)\nF[[]int](x)\nF[int, string](x)\nn := size_of[T]()\np := ptr_null[*T]()", ""},
	{"x := []byte(s)\ny := string(b)\nz := make(chan T, 4)\nw := make(map[string]int)\nv := make([]T, 0, 8)", ""},
	{"x := map[string]int{\n \"a\": 1,\n \"b\": 2,\n}", "x := map[string]int{\"a\": 1, \"b\": 2}"},
	{"x := []T{}\ny := [3]int{1, 2, 3}\nz := [][]int{{1, 2}, {3}}\np := []Point{{X: 1}, {2, 3}}", ""},
	{"p := &Point{X: 1}\nq := pkg.T{}\nr := Stack[int]{}", ""},
	{"if x == y {}", "if x == y {\n}"},
	{"if x == (T{}) {}", "if x == (T{}) {\n}"},
	{"if f(T{1}) {} else if b {} else {}", "if f(T{1}) {\n} else if b {\n} else {\n}"},
	{"if v := []int{1}; len(v) > 0 {}", "if v := []int{1}; len(v) > 0 {\n}"},
	{"if Some(v) := f() {}", "if Some(v) := f() {\n}"},
	{"if a, b := f(); a {}", "if a, b := f(); a {\n}"},
	{"if x := g(); Ok((a, _)) := x {}", "if x := g(); Ok((a, _)) := x {\n}"},
	{"if Shape.Circle(r) | Shape.Empty := s {}", "if Shape.Circle(r) | Shape.Empty := s {\n}"},
	{"for {}", "for {\n}"},
	{"for x < n {}", "for x < n {\n}"},
	{"for i := 0; i < n; i++ {}", "for i := 0; i < n; i++ {\n}"},
	{"for ; ; i++ {}", "for ; ; i++ {\n}"},
	{"for ;; {}", "for {\n}"},
	{"for range 10 {}", "for range 10 {\n}"},
	{"for i := range n {}", "for i := range n {\n}"},
	{"for _, v := range []int{1} {}", "for _, v := range []int{1} {\n}"},
	{"for Some(x) := next() {}", "for Some(x) := next() {\n}"},
	{"outer: for { break outer; continue outer }", "outer:\nfor {\n\tbreak outer\n\tcontinue outer\n}"},
	{"switch x {\ncase 1, 2:\n f()\ndefault:\n}", "switch x {\ncase 1, 2:\n\tf()\ndefault:\n}"},
	{"switch {\ncase a > 0:\n}", ""},
	{"switch x := f(); {}", "switch x := f(); {\n}"},
	{"select {\ncase v := <-ch:\n use(v)\ncase <-done:\n return\ncase out <- 1:\ndefault:\n}", "select {\ncase v := <-ch:\n\tuse(v)\ncase <-done:\n\treturn\ncase out <- 1:\ndefault:\n}"},
	{"ch <- v\nx := <-ch", ""},
	{"scope {\n go f(a)\n _ = go f()\n}", "scope {\n\tgo f(a)\n\t_ = go f()\n}"},
	{"t := go func() int { return 1 }()\ndefer t.wait()", "t := go func() int {\n\treturn 1\n}()\ndefer t.wait()"},
	{"f := own func(v mut T) { v.x++ }", "f := own func(v mut T) {\n\tv.x++\n}"},
	{"return", ""},
	{"return (a, b), ()", ""},
	{"area := match s { Circle(r) => 3.14 * r * r, Rect(w, h) => { x := w * h; x }, _ => 0.0 }",
		"area := match s {\n\tCircle(r) => 3.14 * r * r\n\tRect(w, h) => {\n\t\tx := w * h\n\t\tx\n\t}\n\t_ => 0.0\n}"},
	{"match x {\n -1 | 1 => return x\n n if n > 10 => continue\n Some(Ok((a, \"s\"))) => x = 1\n None => break\n true => ch <- 1\n Option[int].Some('c') => i++\n pkg.E.V => {}\n V() => if a { b() }\n}",
		"match x {\n\t-1 | 1 => return x\n\tn if n > 10 => continue\n\tSome(Ok((a, \"s\"))) => x = 1\n\tNone => break\n\ttrue => ch <- 1\n\tOption[int].Some('c') => i++\n\tpkg.E.V => {\n\t}\n\tV() => if a {\n\t\tb()\n\t}\n}"},
	{"match (T{}) { _ => 1 }", "match (T{}) {\n\t_ => 1\n}"},
	{"shared := move(x)\nmove := shared(shared)", ""},
	{"f(a, b...)", ""},
	{"const n = 3", ""},
	{"match f(x)? {\n Ok(()) => return Err(errorf(\"n %d\", n))\n}", "match f(x)? {\n\tOk(()) => return Err(errorf(\"n %d\", n))\n}"},
	{"match (a, b) { (0, _) => return 1, 2\n (x, y) => return x, y }", "match (a, b) {\n\t(0, _) => return 1, 2\n\t(x, y) => return x, y\n}"},
	{"match v { 1 => x = 2, 2 => x, y = y, x\n _ => {} }", "match v {\n\t1 => x = 2\n\t2 => x, y = y, x\n\t_ => {\n\t}\n}"},
	{"if x := <-ch; x.is_some() && p.0 > p.1 {}", "if x := <-ch; x.is_some() && p.0 > p.1 {\n}"},
	{"for x := range xs.filter(func(v int) bool { return v > 0 }) {}", "for x := range xs.filter(func(v int) bool {\n\treturn v > 0\n}) {\n}"},
	{"m.with(func(v mut T) { v.n += 1 })", "m.with(func(v mut T) {\n\tv.n += 1\n})"},
	{"x := a /* c\n */ // d\n\n // e\n .b()", "x := a.b()"},
	{"x := `raw\\n` + \"\\x41\\u00e9\\n\\101\" + '\\'' + 0x_Ff + 0b1 + 0o7 + 1_000 + 1e-9 + 2. + 0x1p4", "x := `raw\\n` + \"\\x41\\u00e9\\n\\101\" + '\\'' + 0x_Ff + 0b1 + 0o7 + 1_000 + 1e-9 + 2. + 0x1p4"},
}

func TestPrintDecls(t *testing.T) {
	for _, c := range decls {
		f, d := parse("package main\n" + c.src + "\n")
		if d.HasErrors() {
			t.Errorf("%q:\n%s", c.src, errText(d))
			continue
		}
		want := c.want
		if want == "" {
			want = c.src
		}
		if got := Print(f); got != "package main\n\n"+want+"\n" {
			t.Errorf("%q: got\n%s", c.src, got)
		}
		roundTrip(t, f)
	}
}

func TestPrintBodies(t *testing.T) {
	for _, c := range bodies {
		f, d := parse("package main\nfunc main() {\n" + c.src + "\n}\n")
		if d.HasErrors() {
			t.Errorf("%q:\n%s", c.src, errText(d))
			continue
		}
		want := c.want
		if want == "" {
			want = c.src
		}
		full := "package main\n\nfunc main() {\n\t" + strings.ReplaceAll(want, "\n", "\n\t") + "\n}\n"
		if got := Print(f); got != full {
			t.Errorf("%q: got\n%s\nwant\n%s", c.src, got, full)
		}
		roundTrip(t, f)
	}
}

func TestDecoding(t *testing.T) {
	f, d := parse("package p\nconst a = \"\\x41\\u00e9\\t\\xff\"\nconst b = '\\n'\nconst c = `a\r\nb`")
	if d.HasErrors() {
		t.Fatal(errText(d))
	}
	lit := func(i int) *ast.BasicLit { return f.Decls[i].(*ast.ConstDecl).Value.(*ast.BasicLit) }
	if s := lit(0).Str; s != "A\u00e9\t\xff" {
		t.Errorf("string %q", s)
	}
	if r := lit(1).Rune; r != '\n' {
		t.Errorf("rune %q", r)
	}
	if s := lit(2).Str; s != "a\nb" {
		t.Errorf("raw %q", s)
	}
	if p := lit(1).Pos; p != (ast.Pos{File: "t.alloy", Line: 3, Col: 11}) {
		t.Errorf("pos %v", p)
	}
}

func TestErrors(t *testing.T) {
	cases := []struct{ src, want string }{
		{"func f() {}", `1:1: error: expected "package" clause`},
		{"package p\nvar x int", "2:1: error: package variables are not allowed"},
		{"package p\nfunc f() {\n x := \n}", "4:1: error: expected expression, found \"}\""},
		{"package p\nfunc f() {\n a b\n c d\n}", "4:4: error: expected newline"},
		{"package p\nfunc f() {\n g(1,\n 2\n )\n}", `expected "," or ")" before the end of the line`},
		{"package p\nfunc f() {\n if x {\n }\n else {}\n}", "else must be on the same line"},
		{"package p\nfunc f() {\n x := \"abc\n}", "3:7: error: string is not closed"},
		{"package p\nfunc f() {\n x := 'ab'\n}", "exactly one character"},
		{"package p\nfunc f() {\n x := 09\n}", "malformed number"},
		{"package p\nfunc f() {\n /* ", "comment is not closed"},
		{"package p\nfunc f() {\n go x\n}", "go needs a function call"},
		{"package p\nfunc f() {\n x := 1\nfunc g() {}", `expected "}"`},
		{"package p\nfunc f(a int, string) {}", "all named or all unnamed"},
		{"package p\nfunc f() { x := $ }", "unexpected character"},
		{"package p\nfunc f() { match x { 1 = 2 } }", `expected "=>"`},
		{"package p\ntype T struct { x int y int }", `expected newline or "}"`},
		{"package p\nfunc f() { " + strings.Repeat("(", 5000) + " }", "nested too deeply"},
	}
	for _, c := range cases {
		_, d := parse(c.src)
		if got := errText(d); !strings.Contains(got, c.want) {
			t.Errorf("%.60q: want %q, got\n%s", c.src, c.want, got)
		}
	}
}

func TestRecovery(t *testing.T) {
	f, d := parse("package p\nfunc a() {\n x := )\n y := 1\n z := ]\n}\nfunc b( {}\nfunc c() {}\n")
	if n := len(d.Diags); n != 3 {
		t.Errorf("want 3 errors, got %d:\n%s", n, errText(d))
	}
	if n := len(f.Decls); n != 3 {
		t.Errorf("want 3 decls, got %d", n)
	}
	_, d = parse("package p\n" + strings.Repeat("func f() { x := ) }\n", 100))
	if n := len(d.Diags); n != maxErrors+1 {
		t.Errorf("want the cap, got %d", n)
	}
}

// snippets returns the sources of the tables above.
func snippets() []string {
	var out []string
	for _, c := range decls {
		out = append(out, "package main\n"+c.src)
	}
	for _, c := range bodies {
		out = append(out, "package main\nfunc main() {\n"+c.src+"\n}")
	}
	return out
}

// TestMutations parses damaged versions of valid programs.
func TestMutations(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	bits := []string{"", "{", "}", "(", ")", "[", "]", ";", "\n", ",", "=>", ":=", "match ", "for ", "if ", "func ", "*", "&", "go ", "`", "\"", "/*", "|", ".", "?"}
	seeds := snippets()
	for i := 0; i < 20000; i++ {
		s := seeds[r.Intn(len(seeds))]
		for n := r.Intn(3) + 1; n > 0; n-- {
			a := r.Intn(len(s) + 1)
			b := min(a+r.Intn(4), len(s))
			s = s[:a] + bits[r.Intn(len(bits))] + s[b:]
		}
		check(t, []byte(s))
	}
}

func check(t *testing.T, src []byte) {
	d := &diag.List{}
	f := ParseFile("t.alloy", src, d)
	out := Print(f)
	if len(d.Diags) > maxErrors+1 {
		t.Fatalf("%d errors", len(d.Diags))
	}
	if !d.HasErrors() {
		g, d2 := parse(out)
		if d2.HasErrors() {
			t.Fatalf("source %q printed as\n%s\n%s", src, out, errText(d2))
		}
		stripPos(reflect.ValueOf(f))
		stripPos(reflect.ValueOf(g))
		if !reflect.DeepEqual(f, g) {
			t.Fatalf("round trip differs for %q:\n%s", src, out)
		}
	}
}

func FuzzParse(f *testing.F) {
	for _, s := range snippets() {
		f.Add([]byte(s))
	}
	f.Fuzz(check)
}
