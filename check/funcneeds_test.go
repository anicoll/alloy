package check

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/diag"
	"github.com/anicoll/alloy/parser"
)

// funcUsesWant checks src and compares, for each function named, the services
// and whether more may be used.
func funcUsesWant(t *testing.T, src string, want map[string]string) {
	t.Helper()
	found, f := funcUsesFor(t, src)
	for name, w := range want {
		fu, ok := found[funcPos(t, f, name)]
		if !ok {
			t.Errorf("%s has no entry", name)
			continue
		}
		got := strings.Join(fu.Services, " ")
		if fu.Unknown {
			got = strings.TrimSpace(got + " ?")
		}
		if got != w {
			t.Errorf("%s = %q, want %q (%v)", name, got, w, fu.Via)
		}
	}
}

// A function without a line uses no services: every drop is seen.
func TestFuncUsesDrops(t *testing.T) {
	funcUsesWant(t, `package main

import "os"

type Temp struct{ Path string }

func (t mut Temp) drop() { _ = os.Remove(t.Path) }

type Holder enum { Held(Temp), Empty }

func make1() Temp { return Temp{Path: "x"} }

func ClearList(xs mut []Temp) { xs.clear() }
func SetFirst(xs mut []Temp) { xs[0] = make1() }
func Truncate(xs mut []Temp) { xs.truncate(1) }
func Discard() { _ = make1() }
func Statement() { make1() }
func Overwrite() { t := make1(); t = make1(); _ = len(t.Path) }
func take(t own Temp) {}
func MovedIn() { take(make1()) }
func MapClear(m mut map[string]Temp) { m.clear() }
func MapReplace(m mut map[string]Temp) { m["a"] = make1() }
func Channel() { c := make(chan Temp, 1); _ = c }
func Optional() { o := Some(make1()); _ = o }
func Variant() { h := Holder.Held(make1()); _ = h }
func Captured() func() { t := make1(); return own func() { _ = len(t.Path) } }
func Task() { t := make1(); go func() { _ = len(t.Path) }() }
func Moved() Temp { t := make1(); return t }
func Kept(t own Temp) Temp { return t }
func Popped(xs mut []Temp) Option[Temp] { return xs.pop() }
func Length(xs []Temp) int { return len(xs) }

func main() {}
`, map[string]string{
		"ClearList": "files", "SetFirst": "files", "Truncate": "files", "Discard": "files",
		"Statement": "files", "Overwrite": "files", "MovedIn": "files", "MapClear": "files",
		"MapReplace": "files", "Channel": "files", "Optional": "files", "Variant": "files",
		"Captured": "files", "Task": "files",
		"Moved": "", "Kept": "", "Popped": "", "Length": "",
	})
}

// A call or a drop through an interface that the function is given is unknown,
// however harmless the implementations here are.
func TestFuncUsesGivenInterface(t *testing.T) {
	funcUsesWant(t, `package main

import "os"

type Shape interface { Area() int }

type Sq struct{ N int }

func (s Sq) Area() int { return s.N * s.N }

type Loud struct{}

func (l Loud) Area() int { _ = os.Getenv("X"); return 0 }

type Quiet struct{ s Shape }

func (q Quiet) Ask() int { return q.s.Area() }

func Total(xs []Shape) int {
	t := 0
	for _, s := range xs { t += s.Area() }
	return t
}
func Through(xs []Shape) int { return Total(xs) }
func One(s Shape) int { return s.Area() }
func Forward(s Shape) int { return One(s) }
func DropAll(xs own []Shape) {}
func Own() int { return Total([]Shape{Sq{N: 1}}) }
func OwnLoud() int { return Total([]Shape{Loud{}}) }
func made() []Shape { return []Shape{Loud{}} }
func FromCall() int { t := 0; for _, s := range made() { t += s.Area() }; return t }
func Concrete() int { return One(Sq{N: 1}) }
func Lambda() func(e error) string { return func(e error) string { return e.message() } }

func main() { _ = Own() + Concrete() + One(Loud{}) + Forward(Sq{}) }
`, map[string]string{
		"Total": "?", "Through": "?", "One": "env ?", "Forward": "?", "DropAll": "?",
		"Own": "", "OwnLoud": "env", "FromCall": "env", "Concrete": "", "Lambda": "?",
	})
}

// A callback that comes out of an enum is found.
func TestFuncUsesFuncInEnum(t *testing.T) {
	funcUsesWant(t, `package main

type Callback enum { Call(func()), Nothing }

func first(c Callback) func() { return func() {} }

func Run(c Callback) {
	f := first(c)
	f()
}

func main() {}
`, map[string]string{"Run": "?"})
}

// Ordinary code is not marked: an error that is read, a sort with a literal.
func TestFuncUsesOrdinaryCode(t *testing.T) {
	funcUsesWant(t, `package main

import (
	"os"
	"slices"
)

func Load(p string) string {
	return match os.ReadTextFile(p) {
		Ok(v) => v,
		Err(e) => e.message(),
	}
}
func Sort(xs mut []int) { slices.SortFunc(xs, func(a, b int) int { return a - b }) }
func SortWith(xs mut []int, cmp func(int, int) int) { slices.SortFunc(xs, cmp) }
func SortPassed(xs mut []int) { SortWith(xs, func(a, b int) int { return a - b }) }

func main() {}
`, map[string]string{"Load": "files", "Sort": "", "SortWith": "?", "SortPassed": ""})
}

// The same program gives the same chains on every run.
func TestFuncUsesSameEveryRun(t *testing.T) {
	const src = `package main

import "os"

func first() { _ = os.ReadTextFile("a") }
func second() { _ = os.ReadTextFile("b") }
func Two(f func(), g func()) { f(); g() }
func Load() { Two(func() { first() }, func() { second() }) }

func main() {}
`
	var want []string
	for i := range 40 {
		found, f := funcUsesFor(t, src)
		got := found[funcPos(t, f, "Load")].Via["files"]
		if i == 0 {
			want = got
		} else if !slices.Equal(got, want) {
			t.Fatalf("run %d: %v, before %v", i, got, want)
		}
	}
	if reflect.DeepEqual(want, []string(nil)) {
		t.Fatal("no chain")
	}
}

// Looking for the chain doesn't try every path.
func TestFuncUsesManyPaths(t *testing.T) {
	src := "package main\n\nimport \"os\"\n\n"
	const layers = 27
	for i := range layers {
		src += fmt.Sprintf("func a%d(f func()) { b%d(f); c%d(f) }\nfunc b%d(f func()) { a%d(f) }\nfunc c%d(f func()) { a%d(f) }\n", i, i, i, i, i+1, i, i+1)
	}
	src += fmt.Sprintf("func a%d(f func()) { off := false; if off { f() } }\n", layers)
	src += "func Start() { a0(func() { _ = os.ReadTextFile(\"x\") }) }\n\nfunc main() {}\n"
	start := time.Now()
	funcUsesWant(t, src, map[string]string{"Start": "files"})
	if d := time.Since(start); d > 30*time.Second {
		t.Errorf("took %v", d)
	}
}

// A program with errors has no MIR to see the drops in: nothing is said to use
// only what is listed, and nothing panics.
func TestFuncUsesWithErrors(t *testing.T) {
	in := library(t)
	var d diag.List
	in.User[""] = []*ast.File{parser.ParseFile("main.alloy", []byte("package main\n\nfunc F() { x := nope; _ = x }\n\nfunc G() {}\n\nfunc main() {}\n"), &d)}
	var found map[ast.Pos]FuncUse
	in.FuncUses = &found
	Check(in, &d)
	if !d.HasErrors() {
		t.Fatal("no error")
	}
	for pos, fu := range found {
		if pos.File == "main.alloy" && pos.Line == 5 && !fu.Unknown {
			t.Errorf("G = %+v, want unknown", fu)
		}
	}
}

// What a channel or a task holds is dropped with it, and a func behind a shared
// borrow of a handle can be replaced.
func TestFuncUsesHandles(t *testing.T) {
	funcUsesWant(t, `package main

import (
	"os"
	"sync"
)

type Temp struct{ Path string }

func (t mut Temp) drop() { _ = os.Remove(t.Path) }

type Hook struct{ f func() }

type Q struct{ c chan Temp }

func DropChan(c own chan Temp) {}
func DropChans(c own []chan Temp) {}
func DropHolder(q own Q) {}
func DropClone(c chan Temp) { d := c.clone(); _ = d }
func DropTask(c own Task[Temp]) {}
func Length(c chan Temp) int { return c.len() }
func SetMutex(m Mutex[func()]) { m.set(own func() {}) }
func WithMutex(m Mutex[Hook]) { m.with(func(h mut Hook) { h.f = own func() {} }) }
func WriteRW(m sync.RWMutex[Hook]) { m.Write(func(h mut Hook) { h.f = own func() {} }) }
func Receive(c chan func()) { c.recv() }

func main() {}
`, map[string]string{
		"DropChan": "files", "DropChans": "files", "DropHolder": "files", "DropClone": "files",
		"DropTask": "files", "Length": "",
		"SetMutex": "?", "WithMutex": "?", "WriteRW": "?", "Receive": "?",
	})
}

// A generator that is given runs its maker's body when asked for a value and
// when dropped.
func TestFuncUsesGivenGenerator(t *testing.T) {
	funcUsesWant(t, `package main

type H struct{ g Gen[int] }

func Range(g own Gen[int]) int { t := 0; for v := range g { t += v }; return t }
func Next(g mut Gen[int]) bool { return g.next().is_some() }
func Field(h mut H) bool { return h.g.next().is_some() }
func Drop(g own Gen[int]) {}
func Through(g own Gen[int]) int { return Range(g) }
func Keep(g own Gen[int]) Gen[int] { return g }

func main() {}
`, map[string]string{"Range": "?", "Next": "?", "Field": "?", "Drop": "?", "Through": "?", "Keep": ""})
}

// A function with an interface parameter that boxes the value hands it to code
// that may call it, whatever the package gives it.
func TestFuncUsesBoxedArgument(t *testing.T) {
	funcUsesWant(t, `package main

type Shape interface{ Area() int }

type Sq struct{ N int }

func (s Sq) Area() int { return s.N }

type Reg struct{ xs []Shape }

func total(xs []Shape) int {
	t := 0
	for _, x := range xs { t += x.Area() }
	return t
}

type Wrap[T Shape] struct{ v T }

func (w Wrap[T]) Area() int { return w.v.Area() }

func (r Reg) run() int { return total(r.xs) }
func Plain(s own Shape) int { return total([]Shape{s}) }
func Boxed[T Shape](x own T) int { return total([]Shape{x}) }
func ViaReg(s own Shape) int { r := Reg{xs: []Shape{s}}; return r.run() }
func Wrapped(s own Shape) int { return total([]Shape{Wrap{v: s}}) }
func InClosure(s own Shape) int { f := own func() int { return total([]Shape{s}) }; return f() }
func Forward(s own Shape) int { return Plain(s) }
func Use() int { return Plain(Sq{}) + Boxed(Sq{}) + ViaReg(Sq{}) + Wrapped(Sq{}) + Forward(Sq{}) }
func Own(s own Shape) int { return total([]Shape{Sq{}}) }
func UseOwn() int { return Own(Sq{}) }

func main() { _ = InClosure(Sq{}) }
`, map[string]string{
		"Plain": "?", "Boxed": "?", "ViaReg": "?", "Wrapped": "?", "InClosure": "?", "Forward": "?",
		"Use": "", "UseOwn": "",
	})
}
