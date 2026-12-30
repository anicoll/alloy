package check

import (
	"reflect"
	"strings"
	"testing"

	"github.com/anicoll/alloy/hir"
)

func fieldsAccepts(t *testing.T, src string) {
	t.Helper()
	if _, errs := checkSrc(t, "t.alloy", program(src)); errs != "" {
		t.Errorf("rejected:\n%s\n---\n%s", src, errs)
	}
}

func fieldsRejects(t *testing.T, src string, wants ...string) {
	t.Helper()
	_, errs := checkSrc(t, "t.alloy", program(src))
	var got []string
	for _, l := range strings.Split(errs, "\n") {
		if _, msg, ok := strings.Cut(l, ": error: "); ok {
			got = append(got, msg)
		}
	}
	for _, want := range wants {
		if !strings.Contains(strings.Join(got, "\n"), want) {
			t.Errorf("%s\n--- want %q in:\n%s", src, want, errs)
		}
	}
}

func TestFieldsReadUnroll(t *testing.T) {
	fieldsAccepts(t, `type Inner struct { X int `+"`kv:\"x\"`"+` }
type U struct {
	Name string `+"`kv:\"name\"`"+`
	Age int
	In Inner
	secret string
}
func main() {
	u := U{Name: "a", Age: 3, In: Inner{X: 1}, secret: "s"}
	for f := range fields(u) { fmt.Println(f.name, f.tag, f.value) }
	p := &u
	for f := range fields(p) { fmt.Println(f.name, f.value) }
	fmt.Println(u.secret)
}`)
}

func TestFieldsConstruction(t *testing.T) {
	fieldsAccepts(t, `type Inner struct { X int }
type U struct { A int; B int; In Inner }
func fill[T any](v mut T) {
	for f := range fields(v) { f.value = f.value }
}
func main() {
	var u U
	for f := range fields(u) { f.value = f.value }
	fill(u.In)
	var v U
	fill(v)
	fmt.Println(u, v)
}`)
}

func TestFieldsGenericNested(t *testing.T) {
	fieldsAccepts(t, `type Inner struct { X int }
type U struct { Name string; In Inner }
func dump[T any](v T) {
	match v {
		in Inner => { s := ""; for g := range fields(in) { s += g.name }; fmt.Println(s) },
		_ => fmt.Println("other"),
	}
}
func main() {
	u := U{Name: "a", In: Inner{X: 1}}
	for f := range fields(u) { dump(f.value) }
}`)
}

func TestVariantsReadUnroll(t *testing.T) {
	fieldsAccepts(t, `type Shape enum { Circle(float64); Rect(float64, float64); Dot }
type Pl enum { One(float64); Two(float64, float64) }
type P enum { One(string, int); Two(string, int) }
func main() {
	s := Shape.Rect(1, 2)
	for f := range variants(s) { fmt.Println(f.name, f.tag) }
	p := &s
	for f := range variants(p) { fmt.Println(f.name) }
	t2 := Pl.Two(1.5, 2.5)
	for f := range variants(t2) { fmt.Println(f.name, f.value) }
	p2 := P.One("a", 1)
	for f := range variants(p2) { fmt.Println(f.name, f.value.1) }
	o := Some("s")
	for f := range variants(o) {
		x := f.value
		fmt.Println(f.value, x)
		match f.value { s string => { fmt.Println(s) }, _ => {} }
	}
}`)
}

func TestFieldsBreakContinueReturn(t *testing.T) {
	fieldsAccepts(t, `type U struct { A int; B int; C int }
func first(v U) int {
	for f := range fields(v) {
		if f.name == "B" { return f.value }
	}
	return 0
}
func main() {
	u := U{A: 1, B: 2, C: 3}
	n := 0
	for f := range fields(u) {
		if f.name == "B" { break }
		n++
	}
	for f := range fields(u) {
		if f.name == "B" { continue }
		n++
	}
outer:
	for f := range fields(u) {
		for { if f.name == "A" { break outer } }
	}
outer2:
	for f := range fields(u) {
		for { if f.name == "A" { continue outer2 } }
	}
	fmt.Println(n, first(u))
}`)
}

func TestFieldsMoveAndDropRead(t *testing.T) {
	fieldsAccepts(t, `type D struct { s string }
func (d mut D) drop() {}
func main() {
	d := D{s: "x"}
	for f := range fields(d) { fmt.Println(f.name, f.value) }
	u := structLike()
	_ = u
}
func structLike() int { return 1 }`)
	fieldsAccepts(t, `type U struct { Name string; Age int }
func main() {
	u := U{Name: "a", Age: 3}
	for f := range fields(u) {
		if f.name == "Name" { s := move(f.value); fmt.Println(s) }
	}
}`)
}

func TestFieldsMatchArmsOnEnumDispatch(t *testing.T) {
	// A match type arm for an enum type argument (Option[string] here)
	// selects statically, as SPEC 4.3 requires.
	fieldsAccepts(t, `type U struct { Nick Option[string]; Age int }
func put[T any](v mut T) {
	match v {
		s string => { s = "bob" },
		o Option[string] => { o = Some("n") },
		n int => { n = 7 },
		_ => {}
	}
}
func main() {
	var u U
	for f := range fields(u) { put(f.value) }
	fmt.Println(u)
}`)
}

func TestFieldsRoundDispatch(t *testing.T) {
	// A match on f.value inside the round branches on the concrete
	// field type (SPEC 4.3), with no helper call: scalar, Option and
	// struct-recursion arms all dispatch in the round.
	fieldsAccepts(t, `type Inner struct { X int }
type U struct { Name string; Age int; Nick Option[string]; In Inner }
func main() {
	u := U{Name: "a", Age: 3, Nick: Some("n"), In: Inner{X: 1}}
	for f := range fields(u) {
		match f.value {
			s string => fmt.Println(s),
			n int => fmt.Println(n),
			o Option[string] => fmt.Println(o),
			in Inner => { for g := range fields(in) { fmt.Println(g.name, g.value) } },
			_ => fmt.Println("other"),
		}
	}
}`)
	// Exhaustiveness is judged on the live arms: without _, the one
	// arm that matches in each round covers that round.
	fieldsAccepts(t, `type U struct { Name string; Age int }
func main() {
	u := U{Name: "a", Age: 3}
	for f := range fields(u) {
		match f.value {
			s string => fmt.Println(s),
			n int => fmt.Println(n),
		}
	}
}`)
	// A type pattern on an ordinary concrete local is still an error.
	fieldsRejects(t, `func main() { s := "x"; match s { v string => fmt.Println(v), _ => {} } }`,
		"a type pattern needs an interface value, not a string")
}

func TestFieldsRejects(t *testing.T) {
	fieldsRejects(t, `func main() { x := 3; for f := range fields(x) { fmt.Println(f.name) } }`,
		"fields needs a struct value, not int")
	fieldsRejects(t, `type U struct { A int }
func main() { u := U{A: 1}; for f := range variants(u) { fmt.Println(f.name) } }`,
		"variants needs an enum value, not U")
	fieldsRejects(t, `type U struct { A int }
func main() { u := U{A: 1}; x := fields(u); fmt.Println(x) }`,
		"fields may only be used in a range head")
	fieldsRejects(t, `type E enum { A(int) }
func main() { e := E.A(1); for f := range variants(e) { f.value = f.value } }`,
		"can't assign to f.value: a variants loop is read only")
	fieldsRejects(t, `type U struct { A int }
func main() { u := U{A: 1}; for i, f := range fields(u) { fmt.Println(i, f.name) } }`,
		"a fields loop gives one variable")
}

// Assigning to the fields of a complete value constructs nothing, so a struct
// with no zero value will do.
func TestFieldsAssignWithoutZero(t *testing.T) {
	fieldsAccepts(t, `type Mode enum { On; Off }
type NZ struct { M Mode; Name string }
func set(v mut NZ) {
	for f := range fields(v) {
		match f.value {
			s string => { s = "b" },
			_ => {}
		}
	}
}
func main() { v := NZ{M: Mode.On, Name: "a"}; set(v); fmt.Println(v.Name) }`)
	fieldsRejects(t, `type Mode enum { On; Off }
type NZ struct { M Mode; Name string }
func main() { var v NZ; for f := range fields(v) { fmt.Println(f.name) } }`,
		"has no zero value")
}

// walkHIR visits every hir node reachable from v, descending only through
// hir values so type graphs are not traversed.
func walkHIR(v reflect.Value, seen map[uintptr]bool, visit func(any)) {
	if !v.IsValid() {
		return
	}
	switch v.Kind() {
	case reflect.Interface, reflect.Ptr:
		if v.IsNil() {
			return
		}
		if v.Kind() == reflect.Ptr {
			p := v.Pointer()
			if seen[p] {
				return
			}
			seen[p] = true
		}
		visit(v.Interface())
		walkHIR(v.Elem(), seen, visit)
	case reflect.Struct:
		if v.Type().PkgPath() != reflect.TypeOf(hir.Block{}).PkgPath() {
			return
		}
		for i := 0; i < v.NumField(); i++ {
			if v.Type().Field(i).PkgPath != "" {
				continue
			}
			walkHIR(v.Field(i), seen, visit)
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			walkHIR(v.Index(i), seen, visit)
		}
	}
}

// mainHIR returns the index loads and byte constants in the main package's
// functions of p.
func mainHIR(p *hir.Program) (indexes int, consts map[int64]bool) {
	consts = map[int64]bool{}
	for _, fn := range p.Funcs {
		if !strings.HasPrefix(fn.Sym, "main.") || fn.Body == nil {
			continue
		}
		walkHIR(reflect.ValueOf(fn.Body), map[uintptr]bool{}, func(n any) {
			switch n := n.(type) {
			case *hir.Index:
				indexes++
			case *hir.Const:
				switch v := n.V.(type) {
				case int64:
					consts[v] = true
				case uint64:
					consts[int64(v)] = true
				}
			}
		})
	}
	return indexes, consts
}

// An in-range constant string index folds to the constant byte: no index
// load remains. An out-of-range one keeps the runtime load (and its bounds
// panic), exactly as before.
func TestConstStringIndex(t *testing.T) {
	p, errs := checkSrc(t, "t.alloy", program(`type U struct { Abc string; Xy int }
func sink(b byte) int { return int(b) }
func main() {
	u := U{Abc: "a", Xy: 1}
	s := sink("abc"[1])
	for f := range fields(u) { s += sink(f.name[0]) }
	fmt.Println(s)
}`))
	if errs != "" {
		t.Fatalf("rejected:\n%s", errs)
	}
	indexes, consts := mainHIR(p)
	if indexes != 0 {
		t.Errorf("in-range const string indexes left %d index loads, want 0", indexes)
	}
	for _, want := range []int64{'A', 'X', 'b'} {
		if !consts[want] {
			t.Errorf("no constant byte %d in HIR (consts %v)", want, consts)
		}
	}

	p, errs = checkSrc(t, "t.alloy", program(`func main() { fmt.Println("abc"[9]) }`))
	if errs != "" {
		t.Fatalf("out-of-range index rejected at check time:\n%s", errs)
	}
	if indexes, _ := mainHIR(p); indexes == 0 {
		t.Error("out-of-range const string index folded; want the runtime index load")
	}
	fieldsRejects(t, `func main() { fmt.Println("abc"[-1]) }`, "index -1 is out of range")
}

// callsTo counts calls to functions whose symbol has the given prefix in
// the main package's functions of p.
func callsTo(p *hir.Program, symPrefix string) int {
	n := 0
	for _, fn := range p.Funcs {
		if !strings.HasPrefix(fn.Sym, "main.") || fn.Body == nil {
			continue
		}
		walkHIR(reflect.ValueOf(fn.Body), map[uintptr]bool{}, func(node any) {
			if call, ok := node.(*hir.Call); ok && call.Fn != nil && strings.HasPrefix(call.Fn.Sym, symPrefix) {
				n++
			}
		})
	}
	return n
}

// windowsAndStrConsts counts window (slice) nodes and collects the string
// constants in the main package's functions of p.
func windowsAndStrConsts(p *hir.Program) (int, map[string]bool) {
	windows := 0
	strs := map[string]bool{}
	for _, fn := range p.Funcs {
		if !strings.HasPrefix(fn.Sym, "main.") || fn.Body == nil {
			continue
		}
		walkHIR(reflect.ValueOf(fn.Body), map[uintptr]bool{}, func(n any) {
			switch n := n.(type) {
			case *hir.Window:
				windows++
			case *hir.Const:
				if s, ok := n.V.(string); ok {
					strs[s] = true
				}
			}
		})
	}
	return windows, strs
}

// A slice on a constant string with constant in-range bounds stays a
// borrowed window, exactly as a slice on a variable: ""[:] windows, so
// ownership and lifetime diagnostics see the borrow. The constant value
// is recovered downstream instead: strings.Index and clone still fold on
// a constant slice (TestConstStringClone covers clone). Out-of-range
// constant bounds keep the runtime window (and its panic), exactly as
// before; a negative bound still errors in indexValue.
func TestConstStringSlice(t *testing.T) {
	p, errs := checkSrc(t, "t.alloy", program(`func sink(s string) int { return len(s) }
func main() {
	a := sink("hello"[1:3])
	b := sink("hello"[2:])
	c := sink("hello"[:2])
	d := sink("hello"[:])
	fmt.Println(a, b, c, d)
}`))
	if errs != "" {
		t.Fatalf("rejected:\n%s", errs)
	}
	if windows, _ := windowsAndStrConsts(p); windows < 4 {
		t.Errorf("in-range const string slices left %d windows, want at least 4 (each slice stays a window)", windows)
	}
	if _, strs := windowsAndStrConsts(p); !strs["hello"] {
		t.Errorf("no constant string %q in HIR (consts %v)", "hello", strs)
	}

	p, errs = checkSrc(t, "t.alloy", program(`func main() { k := ""[:]; fmt.Println(k) }`))
	if errs != "" {
		t.Fatalf("rejected:\n%s", errs)
	}
	if windows, _ := windowsAndStrConsts(p); windows == 0 {
		t.Error(`""[:] folded away; want the borrowed window`)
	}

	// strings.Index on a constant slice (nested included) still folds to
	// the constant index and leaves no call.
	p, errs = checkSrc(t, "t.alloy", program(`import (
	"fmt"
	"strings"
)
func sink(n int) int { return n }
func main() {
	a := sink(strings.Index("hello"[1:3], "l"))
	b := sink(strings.Index("hello"[:], "ell"))
	c := sink(strings.Index("hello"[1:3][1:], ""))
	fmt.Println(a, b, c)
}`))
	if errs != "" {
		t.Fatalf("rejected:\n%s", errs)
	}
	if n := callsTo(p, "strings.Index"); n != 0 {
		t.Errorf("constant strings.Index on a slice left %d calls, want 0", n)
	}
	_, consts := mainHIR(p)
	for _, want := range []int64{1, 2} {
		if !consts[want] {
			t.Errorf("no constant %d in HIR (consts %v)", want, consts)
		}
	}

	for _, src := range []string{
		`func main() { fmt.Println("hello"[1:9]) }`,
		`func main() { fmt.Println("hello"[3:2]) }`,
		`func f(s string) int { return len(s[1:3]) }
func main() { fmt.Println(f("hello")) }`,
	} {
		p, errs = checkSrc(t, "t.alloy", program(src))
		if errs != "" {
			t.Fatalf("%s rejected at check time:\n%s", src, errs)
		}
		if windows, _ := windowsAndStrConsts(p); windows == 0 {
			t.Errorf("%s folded; want the runtime window", src)
		}
	}
	fieldsRejects(t, `func main() { fmt.Println("hello"[-1:2]) }`, "index -1 is out of range")
}

// walkOwnHIR is walkHIR without descending into called functions: only
// the root body's own nodes are visited.
func walkOwnHIR(v reflect.Value, seen map[uintptr]bool, visit func(any)) {
	if !v.IsValid() {
		return
	}
	switch v.Kind() {
	case reflect.Interface, reflect.Ptr:
		if v.IsNil() {
			return
		}
		if v.Kind() == reflect.Ptr {
			p := v.Pointer()
			if seen[p] {
				return
			}
			seen[p] = true
		}
		if _, isFunc := v.Interface().(*hir.Func); isFunc {
			return
		}
		visit(v.Interface())
		walkOwnHIR(v.Elem(), seen, visit)
	case reflect.Struct:
		if v.Type().PkgPath() != reflect.TypeOf(hir.Block{}).PkgPath() {
			return
		}
		for i := 0; i < v.NumField(); i++ {
			if v.Type().Field(i).PkgPath != "" {
				continue
			}
			walkOwnHIR(v.Field(i), seen, visit)
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			walkOwnHIR(v.Index(i), seen, visit)
		}
	}
}

// callsInMainBody counts calls whose callee symbol contains sub in
// main.main's own body, and collects its string constants there.
func callsInMainBody(p *hir.Program, sub string) (int, map[string]bool) {
	calls := 0
	strs := map[string]bool{}
	for _, fn := range p.Funcs {
		if fn.Sym != "main.main" || fn.Body == nil {
			continue
		}
		walkOwnHIR(reflect.ValueOf(fn.Body), map[uintptr]bool{}, func(n any) {
			switch n := n.(type) {
			case *hir.Call:
				if n.Fn != nil && strings.Contains(n.Fn.Sym, sub) {
					calls++
				}
			case *hir.Const:
				if s, ok := n.V.(string); ok {
					strs[s] = true
				}
			}
		})
	}
	return calls, strs
}

// clone of a constant string is the constant itself: no clone call remains
// in main's body, and the result still typechecks as an owned string in a
// declaration and an assignment. Clone of a non-constant still calls the
// generated clone, which allocates.
func TestConstStringClone(t *testing.T) {
	p, errs := checkSrc(t, "t.alloy", program(`func main() {
	s := "hello"[1:3].clone()
	name := "x"
	name = "years".clone()
	fmt.Println(s, name)
}`))
	if errs != "" {
		t.Fatalf("rejected:\n%s", errs)
	}
	if n, _ := callsInMainBody(p, "clone"); n != 0 {
		t.Errorf("constant string clone left %d clone calls in main, want 0", n)
	}
	_, strs := callsInMainBody(p, "clone")
	for _, want := range []string{"el", "years"} {
		if !strs[want] {
			t.Errorf("no constant string %q in main body (consts %v)", want, strs)
		}
	}

	p, errs = checkSrc(t, "t.alloy", program(`func f(s string) string { return s.clone() }
func main() { fmt.Println(f("hello")) }`))
	if errs != "" {
		t.Fatalf("rejected:\n%s", errs)
	}
	if n := callsTo(p, "clone"); n == 0 {
		t.Error("clone of a non-constant string folded; want the runtime clone call")
	}
}

// strings.Index on two constant strings folds to the constant byte index
// (found, absent, empty needle, empty haystack) and leaves no call. A
// non-constant argument keeps the call, and a user-written Index never
// folds: the fold keys on the resolved function's origin package.
func TestConstStringsIndex(t *testing.T) {
	p, errs := checkSrc(t, "t.alloy", program(`import (
	"fmt"
	"strings"
)
func sink(n int) int { return n }
func main() {
	a := sink(strings.Index("hello", "ll"))
	b := sink(strings.Index("hello", "z"))
	c := sink(strings.Index("hello", ""))
	d := sink(strings.Index("", "x"))
	e := sink(strings.Index("", ""))
	fmt.Println(a, b, c, d, e)
}`))
	if errs != "" {
		t.Fatalf("rejected:\n%s", errs)
	}
	if n := callsTo(p, "strings.Index"); n != 0 {
		t.Errorf("constant strings.Index left %d calls, want 0", n)
	}
	_, consts := mainHIR(p)
	for _, want := range []int64{2, -1} {
		if !consts[want] {
			t.Errorf("no constant %d in HIR (consts %v)", want, consts)
		}
	}

	p, errs = checkSrc(t, "t.alloy", program(`import (
	"fmt"
	"strings"
)
func find(s string) int { return strings.Index(s, "ll") }
func main() { fmt.Println(find("hello")) }`))
	if errs != "" {
		t.Fatalf("rejected:\n%s", errs)
	}
	if n := callsTo(p, "strings.Index"); n == 0 {
		t.Error("strings.Index on a non-constant argument folded; want the runtime call")
	}

	p, errs = checkSrc(t, "t.alloy", program(`func Index(s string, sub string) int { return 99 }
func main() { fmt.Println(Index("0123456789abcdefghij", "hij")) }`))
	if errs != "" {
		t.Fatalf("rejected:\n%s", errs)
	}
	if n := callsTo(p, "main.Index"); n == 0 {
		t.Error("user-defined Index was not called")
	}
	if _, consts := mainHIR(p); consts[17] {
		t.Error("user-defined Index folded to the std result 17")
	}
}

// Borrowing the operand mutably takes a second pass, and the errors of a
// function must survive it.
func TestFieldsOperandErrorsKept(t *testing.T) {
	fieldsRejects(t, `type U struct { A string }
func main() {
	x := 3
	for f := range fields(x) { _ = f.name }
	xs := []U{U{}}
	for f := range fields(xs[0]) { f.value = "z" }
}`, "fields needs a struct value, not int")
}

// A folded call or index is an ordinary value, as if nothing had been folded.
func TestFoldedValuesAreNotConstants(t *testing.T) {
	const imports = "package main\nimport (\"fmt\"\n\"strings\")\n"
	_, errs := checkSrc(t, "t.alloy", imports+`const s = "abc"
type U struct { A int }
func main() {
	if strings.Index(s, "=") >= 0 {
		fmt.Println(s[strings.Index(s, "="):], s[:strings.Index(s, "=")+0])
	}
	fmt.Println(s[0]-'b' < 26, byte(s[2]+200), s[1:].clone())
	for f := range fields(U{}) {
		if i := strings.Index(f.tag, ":"); i >= 0 {
			fmt.Println(f.tag[i:], f.name[strings.Index(f.tag, ":")], f.name[0]-'z')
		}
	}
}`)
	if errs != "" {
		t.Errorf("rejected:\n%s", errs)
	}
	// Neither an array length nor const data.
	for _, expr := range []string{`strings.Index("abc", "c")`, `"abc"[1]`, `[]int{strings.Index("abc", "c")}`, `"abc"[1:].clone()`} {
		use := "func main() { fmt.Println(k, strings.Index) }"
		if _, errs = checkSrc(t, "t.alloy", imports+"const k = "+expr+"\n"+use); !strings.Contains(errs, "k is not constant") {
			t.Errorf("const k = %s: %s", expr, errs)
		}
		if _, errs = checkSrc(t, "t.alloy", imports+"var a ["+expr+"]int\nfunc main() { fmt.Println(a, strings.Index) }"); errs == "" {
			t.Errorf("[%s]int was accepted", expr)
		}
	}
}

func TestVariantsReadOnly(t *testing.T) {
	const decls = `type W struct { N int }
func (w mut W) inc() { w.N++ }
func bump(v mut int) { v++ }
`
	for _, c := range [][3]string{
		{"int", "bump(f.value)", "a variants loop is read only"},
		{"int", "f.value = 2", "a variants loop is read only"},
		{"W", "f.value.inc()", "a variants loop is read only"},
		{"*W", "f.value.N = 2", "read"},
		{"[]int", "f.value.append(1)", "a variants loop is read only"},
		{"[]int", "f.value[0] = 1", "a variants loop is read only"},
		{"string", "f.value += \"x\"", "a variants loop is read only"},
		{"int, string", "f.value.0 = 2", "a variants loop is read only"},
		{"int, string", "bump(f.value.0)", "a variants loop is read only"},
	} {
		fieldsRejects(t, decls+"type E enum { A("+c[0]+") }\nfunc set(e mut E) { for f := range variants(e) { "+c[1]+" } }\nfunc main() {}", c[2])
	}
}
