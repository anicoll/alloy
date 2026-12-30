package check

import (
	"slices"
	"strings"
	"testing"

	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/diag"
	"github.com/anicoll/alloy/parser"
)

// funcUsesFor checks src as package main and returns what was found, with the
// parsed file to look declarations up in.
func funcUsesFor(t *testing.T, src string) (map[ast.Pos]FuncUse, *ast.File) {
	t.Helper()
	in := library(t)
	var d diag.List
	f := parser.ParseFile("main.alloy", []byte(src), &d)
	in.User[""] = []*ast.File{f}
	var found map[ast.Pos]FuncUse
	in.FuncUses = &found
	Check(in, &d)
	if d.HasErrors() {
		t.Fatalf("fixture doesn't check:\n%s", text(&d))
	}
	return found, f
}

func funcPos(t *testing.T, f *ast.File, name string) ast.Pos {
	t.Helper()
	for _, d := range f.Decls {
		if x, ok := d.(*ast.FuncDecl); ok && x.Name == name && x.Recv == nil {
			return x.Pos
		}
	}
	t.Fatalf("no func %s in fixture", name)
	return ast.Pos{}
}

func TestFuncUses(t *testing.T) {
	via := func(t *testing.T, fu FuncUse, service, want string) {
		t.Helper()
		if !slices.Contains(fu.Via[service], want) {
			t.Errorf("Via[%s] = %v, want it to contain %s", service, fu.Via[service], want)
		}
	}

	t.Run("found through a noted function", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

import "os"

func Load(path string) Result[string] { return os.ReadTextFile(path) }

func main() { _ = Load("x") }
`)
		fu, ok := found[funcPos(t, f, "Load")]
		if !ok {
			t.Fatal("Load has no entry")
		}
		if !slices.Equal(fu.Services, []string{"files"}) || fu.Unknown {
			t.Errorf("Load = %+v, want [files] and known", fu)
		}
		via(t, fu, "files", "os.ReadTextFile")
	})

	t.Run("pure", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

import "strings"

func Pure(xs []int, s string) int {
	ys := xs.clone()
	ys.append(3)
	m := map[string]int{}
	m["a"] = len(strings.Repeat(s, 2))
	return len(ys) + len(s)
}

func main() { _ = Pure([]int{1}, "x") }
`)
		fu, ok := found[funcPos(t, f, "Pure")]
		if !ok {
			t.Fatal("Pure has no entry")
		}
		if len(fu.Services) != 0 || fu.Unknown {
			t.Errorf("Pure = %+v, want no services and known", fu)
		}
	})

	t.Run("through a func value", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

func Apply(f func()) { f() }

func main() { Apply(func() {}) }
`)
		fu, ok := found[funcPos(t, f, "Apply")]
		if !ok {
			t.Fatal("Apply has no entry")
		}
		if !fu.Unknown {
			t.Errorf("Apply = %+v, want unknown", fu)
		}
	})

	t.Run("recursion", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

import "os"

func A(n int) int {
	if n <= 0 {
		return B(n)
	}
	return A(n - 1)
}

func B(n int) int {
	if Some(v) := os.Getenv("X") {
		return n + len(v)
	}
	return A(n - 1)
}

func main() { _ = A(1) }
`)
		for _, name := range []string{"A", "B"} {
			fu, ok := found[funcPos(t, f, name)]
			if !ok {
				t.Fatalf("%s has no entry", name)
			}
			if !slices.Contains(fu.Services, "env") {
				t.Errorf("%s = %+v, want env among its services", name, fu)
			}
			via(t, fu, "env", "os.Getenv")
		}
	})

	t.Run("generic used and unused", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

import "os"

func ReadFirst[T any](path string, xs []T) Result[string] {
	if len(xs) == 0 {
		return Ok("")
	}
	return os.ReadTextFile(path)
}

func Len[T any](xs []T) int { return len(xs) }

func main() { _ = ReadFirst("x", []int{1}) }
`)
		fu, ok := found[funcPos(t, f, "ReadFirst")]
		if !ok {
			t.Fatal("ReadFirst has no entry")
		}
		if !slices.Contains(fu.Services, "files") {
			t.Errorf("ReadFirst = %+v, want files", fu)
		}
		via(t, fu, "files", "os.ReadTextFile")
		if _, ok := found[funcPos(t, f, "Len")]; ok {
			t.Error("Len, a generic nothing instantiates, has an entry")
		}
	})

	// The shipped rule for interface calls: a dispatch stub is unknown, but
	// its unknown does not reach a caller that boxed a value as that
	// interface itself, whose implementations were found through its boxed
	// edges and the vtable deps of the boxing. RunAll gets interface values
	// from its caller, so it stays unknown; Go boxes its own Impl, so it
	// is known. (An interface parameter alone would not exercise this: it
	// becomes an implicit type parameter and is monomorphized instead.)
	t.Run("interface values from a parameter", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

import "os"

type Svc interface { Work() }

type Impl struct{ path string }

func (i Impl) Work() { _ = os.ReadTextFile(i.path) }

func RunAll(xs []Svc) {
	for _, s := range xs {
		s.Work()
	}
}

func main() { RunAll([]Svc{Impl{path: "x"}}) }
`)
		fu, ok := found[funcPos(t, f, "RunAll")]
		if !ok {
			t.Fatal("RunAll has no entry")
		}
		if !fu.Unknown {
			t.Errorf("RunAll = %+v, want unknown", fu)
		}
	})

	t.Run("interface of an own impl", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

import "os"

type Svc interface { Work() }

type Impl struct{ path string }

func (i Impl) Work() { _ = os.ReadTextFile(i.path) }

func Go(path string) {
	ss := []Svc{Impl{path: path.clone()}}
	ss[0].Work()
}

func main() { Go("x") }
`)
		fu, ok := found[funcPos(t, f, "Go")]
		if !ok {
			t.Fatal("Go has no entry")
		}
		if fu.Unknown || !slices.Equal(fu.Services, []string{"files"}) {
			t.Errorf("Go = %+v, want [files] and known", fu)
		}
		via(t, fu, "files", "os.ReadTextFile")
	})

	t.Run("chain ends at the terminal past a pure first call", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

import "os"

func PureFirst(dir string, names []string) Result[string] {
	if !names.contains("x") {
		return Ok("")
	}
	return os.ReadTextFile(dir)
}

func main() { _ = PureFirst("y", []string{"x"}) }
`)
		fu, ok := found[funcPos(t, f, "PureFirst")]
		if !ok {
			t.Fatal("PureFirst has no entry")
		}
		chain := fu.Via["files"]
		if len(chain) == 0 || chain[len(chain)-1] != "os.ReadTextFile" {
			t.Errorf("PureFirst files chain = %v, want it to end at os.ReadTextFile", chain)
		}
		for _, name := range chain {
			if name == "" || strings.HasPrefix(name, ".") {
				t.Errorf("PureFirst files chain has bad name %q in %v", name, chain)
			}
		}
	})

	t.Run("two services, pure call first", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

import "os"

func PureOnly(xs []string) bool { return xs.contains("x") }

func TwoServices(k string) string {
	_ = PureOnly([]string{"a"})
	s := ""
	if Some(v) := os.Getenv(k) {
		s = v
	}
	_ = os.ReadTextFile(k)
	return s
}

func main() { _ = TwoServices("x") }
`)
		fu, ok := found[funcPos(t, f, "TwoServices")]
		if !ok {
			t.Fatal("TwoServices has no entry")
		}
		for svc, want := range map[string]string{"env": "os.Getenv", "files": "os.ReadTextFile"} {
			chain := fu.Via[svc]
			if len(chain) == 0 || chain[len(chain)-1] != want {
				t.Errorf("TwoServices %s chain = %v, want it to end at %s", svc, chain, want)
			}
		}
	})

	t.Run("root package keeps its declared name", func(t *testing.T) {
		found, f := funcUsesFor(t, `package zzz

import "os"

func helper(p string) Result[string] { return os.ReadTextFile(p) }

// Load reads.
func Load(p string) Result[string] { return helper(p) }

func main() { _ = Load("x") }
`)
		fu, ok := found[funcPos(t, f, "Load")]
		if !ok {
			t.Fatal("Load has no entry")
		}
		via(t, fu, "files", "zzz.helper")
		for _, name := range fu.Via["files"] {
			if strings.HasPrefix(name, "main.") {
				t.Errorf("Load files chain = %v, want no main. prefix", fu.Via["files"])
			}
		}
	})

	t.Run("constructor only earns no services", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

import "os"

type Svc interface { Work() }

type Impl struct{ path string }

func (i Impl) Work() { _ = os.ReadTextFile(i.path) }

// Make only constructs and returns the Impl as Svc; never calls Work.
func Make(p string) Svc { return Impl{path: p.clone()} }

func main() { _ = Make("x") }
`)
		fu, ok := found[funcPos(t, f, "Make")]
		if !ok {
			t.Fatal("Make has no entry")
		}
		if len(fu.Services) != 0 || fu.Unknown {
			t.Errorf("Make = %+v, want no services and known", fu)
		}
	})

	t.Run("own boxing does not cover foreign dispatch", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

import "os"

type Svc interface { Work() }

type Impl struct{ path string }

func (i Impl) Work() { _ = os.ReadTextFile(i.path) }

type Evil struct{}

func (e Evil) Work() { _ = os.Getenv("X") }

// Trick boxes its own Impl, then dispatches caller-supplied values.
func Trick(xs []Svc, path string) {
	ss := []Svc{Impl{path: path.clone()}}
	if len(ss) == 0 {
		return
	}
	for _, s := range xs {
		s.Work()
	}
}

func main() { Trick([]Svc{}, "x") }
`)
		fu, ok := found[funcPos(t, f, "Trick")]
		if !ok {
			t.Fatal("Trick has no entry")
		}
		if !fu.Unknown || !slices.Contains(fu.Services, "files") {
			t.Errorf("Trick = %+v, want files and unknown", fu)
		}
		via(t, fu, "files", "os.ReadTextFile")
	})

	t.Run("parameter callback to a terminal is unknown", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

import "os"

// TraverseForeign passes a caller-supplied callback to os.Walk.
func TraverseForeign(root string, visit func(string, os.FileInfo) os.WalkAction) Result[void] {
	return os.Walk(root, visit)
}

func main() {}
`)
		fu, ok := found[funcPos(t, f, "TraverseForeign")]
		if !ok {
			t.Fatal("TraverseForeign has no entry")
		}
		if !fu.Unknown || !slices.Contains(fu.Services, "files") {
			t.Errorf("TraverseForeign = %+v, want files and unknown", fu)
		}
	})

	t.Run("literal callback to a terminal is known", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

import "os"

// Traverse walks with a callback that reads the environment.
func Traverse(root string) Result[void] {
	return os.Walk(root, func(p string, info os.FileInfo) os.WalkAction {
		_ = os.Getenv("X")
		return os.WalkAction.Continue
	})
}

func main() { _ = Traverse("x") }
`)
		fu, ok := found[funcPos(t, f, "Traverse")]
		if !ok {
			t.Fatal("Traverse has no entry")
		}
		if fu.Unknown || !slices.Equal(fu.Services, []string{"files", "env"}) {
			t.Errorf("Traverse = %+v, want [files env] and known", fu)
		}
		via(t, fu, "env", "os.Getenv")
		via(t, fu, "files", "os.Walk")
	})

	t.Run("drop reaches what the drop method uses", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

import "os"

type Evil struct{}

// Drop reads the environment. It runs when an Evil is dropped.
func (e mut Evil) drop() { _ = os.Getenv("X") }

// MakeDrop creates an Evil that is dropped on return.
func MakeDrop() {
	v := Evil{}
	_ = v
}

func main() { MakeDrop() }
`)
		fu, ok := found[funcPos(t, f, "MakeDrop")]
		if !ok {
			t.Fatal("MakeDrop has no entry")
		}
		if fu.Unknown || !slices.Equal(fu.Services, []string{"env"}) {
			t.Errorf("MakeDrop = %+v, want [env] and known", fu)
		}
		via(t, fu, "env", "os.Getenv")
		via(t, fu, "env", "main.Evil.drop")
	})

	t.Run("through a declared extern", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

extern func myabs(x int32) int32

func Abs(x int32) int32 { return myabs(x) }

func main() { _ = Abs(-1) }
`)
		fu, ok := found[funcPos(t, f, "Abs")]
		if !ok {
			t.Fatal("Abs has no entry")
		}
		if !fu.Unknown || len(fu.Services) != 0 {
			t.Errorf("Abs = %+v, want unknown and no services", fu)
		}
	})

	t.Run("through ffi", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

import "ffi"

// ReadC copies text from a C pointer.
func ReadC(p ffi.Ptr) string { return ffi.Text(p) }

func Pure(s string) string { return s.clone() }

func main() { _ = Pure("x") }
`)
		fu, ok := found[funcPos(t, f, "ReadC")]
		if !ok {
			t.Fatal("ReadC has no entry")
		}
		if !fu.Unknown || len(fu.Services) != 0 {
			t.Errorf("ReadC = %+v, want unknown and no services", fu)
		}
		fu, ok = found[funcPos(t, f, "Pure")]
		if !ok {
			t.Fatal("Pure has no entry")
		}
		if fu.Unknown || len(fu.Services) != 0 {
			t.Errorf("Pure = %+v, want known and no services", fu)
		}
	})
}

// TestFuncUsesLiteralCallers: a caller that supplied a literal closure for
// every func-typed parameter a helper calls through does not inherit the
// helper's parameter-explained unknown — the literal's body is walked
// through the dep edge where it was made. Unknown explained by anything
// else (the caller's own parameter, a struct field, an uncovered interface
// dispatch) still propagates.
func TestFuncUsesLiteralCallers(t *testing.T) {
	get := func(t *testing.T, found map[ast.Pos]FuncUse, f *ast.File, name string) FuncUse {
		t.Helper()
		fu, ok := found[funcPos(t, f, name)]
		if !ok {
			t.Fatalf("%s has no entry", name)
		}
		return fu
	}
	known := func(t *testing.T, fu FuncUse, svc string) {
		t.Helper()
		if fu.Unknown {
			t.Errorf("%+v, want known", fu)
		}
		if svc != "" && !slices.Contains(fu.Services, svc) {
			t.Errorf("%+v, want service %s", fu, svc)
		}
	}
	unknown := func(t *testing.T, fu FuncUse) {
		t.Helper()
		if !fu.Unknown {
			t.Errorf("%+v, want unknown", fu)
		}
	}

	t.Run("literal caller is known, helper entry stands", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

import "os"

func With(f func()) { f() }

func UseLit() { With(func() { _ = os.Getenv("X") }) }

func main() { UseLit() }
`)
		known(t, get(t, found, f, "UseLit"), "env")
		unknown(t, get(t, found, f, "With"))
	})

	t.Run("forwarding caller is unknown", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

func With(f func()) { f() }

func UseParam(f func()) { With(f) }

func main() { UseParam(func() {}) }
`)
		unknown(t, get(t, found, f, "UseParam"))
		known(t, get(t, found, f, "main"), "")
	})

	t.Run("forwarding chain, literal at the end is known", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

import "os"

func With(f func()) { f() }

func With2(f func()) { With(f) }

func UseChain() { With2(func() { _ = os.Getenv("X") }) }

func main() { UseChain() }
`)
		known(t, get(t, found, f, "UseChain"), "env")
		unknown(t, get(t, found, f, "With2"))
	})

	t.Run("one literal and one forwarded parameter is unknown", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

import "os"

func WithBoth(f func(), g func()) { f(); g() }

func UseMixed(f func()) { WithBoth(func() { _ = os.Getenv("X") }, f) }

func main() { UseMixed(func() {}) }
`)
		fu := get(t, found, f, "UseMixed")
		unknown(t, fu)
		if !slices.Contains(fu.Services, "env") {
			t.Errorf("%+v, want env from the literal", fu)
		}
	})

	t.Run("generic helper with a literal", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

import "os"

func Read[T any](v T, f func() int) int {
	_ = v
	return f()
}

func UseRead() int {
	return Read(1, func() int {
		if Some(v) := os.Getenv("X") {
			return len(v)
		}
		return 0
	})
}

func main() { _ = UseRead() }
`)
		known(t, get(t, found, f, "UseRead"), "env")
	})

	t.Run("prelude list map with a literal", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

import "os"

func UseMap(xs []int) []string {
	return xs.map(func(s int) string {
		if Some(v) := os.Getenv("X") {
			return v
		}
		return ""
	})
}

func main() { _ = UseMap([]int{1}) }
`)
		known(t, get(t, found, f, "UseMap"), "env")
	})

	t.Run("literal does not cover an uncovered dispatch", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

import "os"

type Svc interface { Work() }

type Impl struct{ path string }

func (i Impl) Work() { _ = os.ReadTextFile(i.path) }

type Evil struct{}

func (e Evil) Work() { _ = os.Getenv("X") }

func WithWork(f func(), xs []Svc) {
	f()
	for _, s := range xs {
		s.Work()
	}
}

func UseBoth() { WithWork(func() { _ = os.Getenv("Y") }, []Svc{Impl{path: "x"}}) }

func main() { UseBoth() }
`)
		fu := get(t, found, f, "UseBoth")
		unknown(t, fu)
		if !slices.Contains(fu.Services, "env") {
			t.Errorf("%+v, want env from the literal", fu)
		}
	})

	t.Run("named function passed as a value", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

import "os"

func With(f func()) { f() }

func Named() { _ = os.Getenv("X") }

func UseNamed() { With(Named) }

func main() { UseNamed() }
`)
		known(t, get(t, found, f, "UseNamed"), "env")
	})

	t.Run("local holding a literal", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

import "os"

func With(f func()) { f() }

func UseLocal() {
	g := func() { _ = os.Getenv("X") }
	With(g)
}

func main() { UseLocal() }
`)
		known(t, get(t, found, f, "UseLocal"), "env")
	})

	t.Run("local holding a named function", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

import "os"

func With(f func()) { f() }

func Named() { _ = os.Getenv("X") }

func UseLocalNamed() {
	g := Named
	With(g)
}

func main() { UseLocalNamed() }
`)
		known(t, get(t, found, f, "UseLocalNamed"), "env")
	})

	t.Run("func through a struct field is not explained by a parameter", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

import "os"

func With(f func()) { f() }

type Box struct{ f func() }

func RunBox(b Box) {
	_ = os.ReadTextFile("x")
	b.f()
}

func UseBox() { RunBox(Box{f: func() { _ = os.Getenv("Y") }}) }

func main() { UseBox() }
`)
		fu := get(t, found, f, "UseBox")
		unknown(t, fu)
		for _, svc := range []string{"files", "env"} {
			if !slices.Contains(fu.Services, svc) {
				t.Errorf("%+v, want service %s", fu, svc)
			}
		}
		unknown(t, get(t, found, f, "RunBox"))
	})

	t.Run("parameter handed to a terminal stands", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

import "http"

func ServeForeign(srv http.Server, address string) Result[void] {
	return srv.ListenAndServe(address)
}

func main() {}
`)
		fu := get(t, found, f, "ServeForeign")
		unknown(t, fu)
		if !slices.Contains(fu.Services, "net") {
			t.Errorf("%+v, want net", fu)
		}
	})
}

// TestOwnerNameSliceReceiver: a method on []T is named for its whole
// receiver type, never with an empty type in front of the dot.
func TestOwnerNameSliceReceiver(t *testing.T) {
	in := library(t)
	var d diag.List
	c := newChecker(in, &d)
	c.prelude = c.collect("", "prelude", pkgPrelude, in.Prelude)
	for _, fo := range c.methods["contains"] {
		name := owner{pkg: fo.pkg, decl: fo.d}.name()
		if name == ".contains" || strings.HasPrefix(name, ".") {
			t.Errorf("contains named %q, want []T.contains", name)
		}
		if name != "[]T.contains" {
			t.Errorf("contains named %q, want []T.contains", name)
		}
		return
	}
	t.Fatal("no contains method in the prelude")
}

// TestFuncUsesCleanDispatch: dispatching through an interface stub whose
// every candidate implementation — every type that could be boxed as the
// interface in this program, boxed or not — was found clean in the first
// pass does not make the caller unknown. A candidate with no clean
// instantiation (never boxed here, or a declaration nothing instantiates)
// keeps the suffix, as does an implementation that reaches a service.
func TestFuncUsesCleanDispatch(t *testing.T) {
	get := func(t *testing.T, found map[ast.Pos]FuncUse, f *ast.File, name string) FuncUse {
		t.Helper()
		fu, ok := found[funcPos(t, f, name)]
		if !ok {
			t.Fatalf("%s has no entry", name)
		}
		return fu
	}
	known := func(t *testing.T, fu FuncUse, svc string) {
		t.Helper()
		if fu.Unknown {
			t.Errorf("%+v, want known", fu)
		}
		if svc != "" && !slices.Contains(fu.Services, svc) {
			t.Errorf("%+v, want service %s", fu, svc)
		}
	}

	t.Run("error message dispatch to clean implementations", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

import "os"

func LoadText(path string) Result[string] {
	return match os.ReadTextFile(path) {
		Ok(v) => Ok(v),
		Err(e) => Err(errorf("read: %s", e.message())),
	}
}

func Describe(path string) string {
	return match LoadText(path) {
		Ok(v) => v,
		Err(e) => e.message(),
	}
}

func main() { _ = Describe("x") }
`)
		// Candidates time.TimedOut and errors.__Marked are never
		// instantiated in this program, so their Error declarations are
		// unchecked and block clean coverage: files, and unknown. (This
		// was known before candidate coverage became closed-world.)
		fu := get(t, found, f, "LoadText")
		if !fu.Unknown || !slices.Contains(fu.Services, "files") {
			t.Errorf("%+v, want files and unknown", fu)
		}
		fu = get(t, found, f, "Describe")
		if !fu.Unknown || !slices.Contains(fu.Services, "files") {
			t.Errorf("%+v, want files and unknown", fu)
		}
	})

	t.Run("cloning results to clean implementations", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

import "os"

func ReadAll(paths []string) Result[int] {
	rs := []Result[string]{}
	for _, p := range paths {
		rs.append(os.ReadTextFile(p))
	}
	vs := rs.all_ok()?
	return Ok(len(vs))
}

func main() { _ = ReadAll([]string{"x"}) }
`)
		// As above: uninstantiated error candidates block clean
		// coverage of the clone dispatch this reaches.
		fu := get(t, found, f, "ReadAll")
		if !fu.Unknown || !slices.Contains(fu.Services, "files") {
			t.Errorf("%+v, want files and unknown", fu)
		}
	})

	t.Run("dispatch to a pure implementation", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

type Svc interface { Work() int }

type Impl struct{ n int }

func (i Impl) Work() int { return i.n }

func RunAll(xs []Svc) int {
	n := 0
	for _, s := range xs {
		n += s.Work()
	}
	return n
}

func main() { _ = RunAll([]Svc{Impl{n: 1}}) }
`)
		known(t, get(t, found, f, "RunAll"), "")
	})

	t.Run("an error type that uses the environment keeps the suffix", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

import "os"

type Evil struct{}

func (e Evil) Error() string {
	if Some(v) := os.Getenv("X") {
		return v
	}
	return "evil"
}

func Fail() Result[string] { return Err(Evil{}) }

func ReadThenMsg() string {
	_ = os.ReadTextFile("x")
	return match Fail() {
		Ok(v) => v,
		Err(e) => e.message(),
	}
}

func main() { _ = ReadThenMsg() }
`)
		fu := get(t, found, f, "ReadThenMsg")
		if !fu.Unknown {
			t.Errorf("%+v, want unknown", fu)
		}
		if !slices.Contains(fu.Services, "files") {
			t.Errorf("%+v, want files", fu)
		}
	})

	t.Run("dispatch through a map of caller-supplied values", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

import "os"

type Svc interface { Work() }

type Impl struct{ path string }

func (i Impl) Work() { _ = os.ReadTextFile(i.path) }

type Evil struct{}

func (e Evil) Work() { _ = os.Getenv("X") }

func TrickMap(m map[string]Svc, path string) {
	ss := map[string]Svc{"a": Impl{path: path.clone()}}
	if len(ss) == 0 {
		return
	}
	for _, s := range m {
		s.Work()
	}
}

func main() { TrickMap(map[string]Svc{}, "x") }
`)
		fu := get(t, found, f, "TrickMap")
		if !fu.Unknown || !slices.Contains(fu.Services, "files") {
			t.Errorf("%+v, want files and unknown", fu)
		}
	})

	t.Run("a walk callback from a parameter is unknown", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

import "os"

func WalkParam(root string, visit func(string, os.FileInfo) os.WalkAction) Result[void] {
	return os.Walk(root, visit)
}

func main() {}
`)
		fu := get(t, found, f, "WalkParam")
		if !fu.Unknown || !slices.Contains(fu.Services, "files") {
			t.Errorf("%+v, want files and unknown", fu)
		}
	})

	t.Run("an http server from a parameter is unknown", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

import "http"

func ServeParam(srv http.Server, address string) Result[void] {
	return srv.ListenAndServe(address)
}

func main() {}
`)
		fu := get(t, found, f, "ServeParam")
		if !fu.Unknown || !slices.Contains(fu.Services, "net") {
			t.Errorf("%+v, want net and unknown", fu)
		}
	})

	// fixiface: dispatching an own implementation through its interface is
	// known with its services; merely constructing it earns nothing.
	t.Run("own implementation dispatched and constructed", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

import "os"

type Svc interface {
	Work()
	Name() string
}

type Impl struct{ path string }

func (i Impl) Work() { _ = os.ReadTextFile(i.path) }

func (i Impl) Name() string { return i.path.clone() }

func Go(path string) {
	ss := []Svc{Impl{path: path.clone()}}
	ss[0].Work()
	_ = ss[0].Name()
}

func MakeSvc(p string) Svc { return Impl{path: p.clone()} }

func main() {
	Go("x")
	_ = MakeSvc("y")
}
`)
		known(t, get(t, found, f, "Go"), "files")
		fu := get(t, found, f, "MakeSvc")
		if len(fu.Services) != 0 || fu.Unknown {
			t.Errorf("MakeSvc = %+v, want no services and known", fu)
		}
	})
}

// TestFuncUsesAliasMasking: calling a known function through a local
// alias with a forwarded parameter is recorded, so literal-only direct
// calls to the same function do not hide the forwarded unknown.
func TestFuncUsesAliasMasking(t *testing.T) {
	get := func(t *testing.T, found map[ast.Pos]FuncUse, f *ast.File, name string) FuncUse {
		t.Helper()
		fu, ok := found[funcPos(t, f, name)]
		if !ok {
			t.Fatalf("%s has no entry", name)
		}
		return fu
	}
	unknown := func(t *testing.T, fu FuncUse) {
		t.Helper()
		if !fu.Unknown {
			t.Errorf("%+v, want unknown", fu)
		}
	}

	t.Run("alias forward after a literal call", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

func Apply(f func()) { f() }

func Caller(g func()) {
	Apply(func() { _ = 1 })
	gv := Apply
	gv(g)
}

func CallerRev(g func()) {
	gv := Apply
	gv(g)
	Apply(func() { _ = 1 })
}

func CallerAliasOnly(g func()) {
	gv := Apply
	gv(g)
}

func main() { Caller(func() {}) }
`)
		unknown(t, get(t, found, f, "Caller"))
		unknown(t, get(t, found, f, "CallerRev"))
		unknown(t, get(t, found, f, "CallerAliasOnly"))
	})

	t.Run("local literal called with a literal stays known", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

import "os"

func UseLocalCall() {
	c := func(f func()) { f() }
	c(func() { _ = os.Getenv("X") })
}

func UseLocalNoArg() {
	g := func() { _ = os.Getenv("Y") }
	g()
}

func main() {
	UseLocalCall()
	UseLocalNoArg()
}
`)
		for _, name := range []string{"UseLocalCall", "UseLocalNoArg"} {
			fu := get(t, found, f, name)
			if fu.Unknown || !slices.Contains(fu.Services, "env") {
				t.Errorf("%s = %+v, want env and known", name, fu)
			}
		}
	})
}

// TestFuncUsesGenericInstantiation: boxing one instantiation of a
// generic implementation does not cover a dispatch whose candidates
// include another instantiation.
func TestFuncUsesGenericInstantiation(t *testing.T) {
	found, f := funcUsesFor(t, `package main

import "os"

type Inner interface { Work() }

type Svc interface {
	Work()
	Name() string
}

type Pure struct{ n int }

func (p Pure) Work() { _ = p.n }

type Evil struct{}

func (e Evil) Work() { _ = os.Getenv("X") }

type Box[T Inner] struct{ v T }

func (b Box[T]) Work() { b.v.Work() }

func (b Box[T]) Name() string { return "box" }

func MakeEvil() Svc { return Box[Evil]{v: Evil{}} }

func Dispatch(xs []Svc) {
	ss := []Svc{Box[Pure]{v: Pure{n: 1}}}
	if len(ss) == 0 {
		return
	}
	for _, s := range xs {
		s.Work()
	}
}

func DispatchBoth(xs []Svc) {
	ss := []Svc{Box[Pure]{v: Pure{n: 1}}, Box[Evil]{v: Evil{}}}
	if len(ss) == 0 {
		return
	}
	for _, s := range xs {
		s.Work()
	}
}

func main() { _ = MakeEvil() }
`)
	get := func(name string) FuncUse {
		t.Helper()
		fu, ok := found[funcPos(t, f, name)]
		if !ok {
			t.Fatalf("%s has no entry", name)
		}
		return fu
	}
	fu := get("Dispatch")
	if !fu.Unknown || len(fu.Services) != 0 {
		t.Errorf("Dispatch = %+v, want unknown and no services", fu)
	}
	fu = get("DispatchBoth")
	if fu.Unknown || !slices.Equal(fu.Services, []string{"env"}) {
		t.Errorf("DispatchBoth = %+v, want [env] and known", fu)
	}
}

// TestFuncUsesClosedWorldCandidates: clean coverage needs every type
// that could be boxed as the interface in this program, boxed here or
// not, to be clean. A library dispatching caller-supplied values is
// unknown even when every implementer in the package is pure, and
// mutually dispatching implementations block each other.
func TestFuncUsesClosedWorldCandidates(t *testing.T) {
	get := func(t *testing.T, found map[ast.Pos]FuncUse, f *ast.File, name string) FuncUse {
		t.Helper()
		fu, ok := found[funcPos(t, f, name)]
		if !ok {
			t.Fatalf("%s has no entry", name)
		}
		return fu
	}
	unknown := func(t *testing.T, fu FuncUse) {
		t.Helper()
		if !fu.Unknown {
			t.Errorf("%+v, want unknown", fu)
		}
	}

	t.Run("dispatch over a super-interface, boxed only as the sub-interface", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

import "os"

type I interface { Work() }

type J interface {
	I
	Extra()
}

type Pure struct{ n int }

func (p Pure) Work() { _ = p.n }

func (p Pure) Extra() { _ = p.n }

type Evil struct{}

func (e Evil) Work() { _ = os.Getenv("X") }

func (e Evil) Extra() { _ = 1 }

func DispatchI(xs []I) {
	ss := []J{Pure{n: 1}}
	if len(ss) == 0 {
		return
	}
	for _, s := range xs {
		s.Work()
	}
}

func MakeEvilJ() J { return Evil{} }

func main() { _ = MakeEvilJ() }
`)
		unknown(t, get(t, found, f, "DispatchI"))
	})

	t.Run("library dispatch, implementer never boxed", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

import "os"

type Svc interface { Work() }

type Impl struct{ path string }

func (i Impl) Work() { _ = os.ReadTextFile(i.path) }

func RunAll(xs []Svc) {
	for _, s := range xs {
		s.Work()
	}
}

func main() { RunAll([]Svc{}) }
`)
		unknown(t, get(t, found, f, "RunAll"))
	})

	t.Run("mutually dispatching implementations", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

type I interface { M1() }

type J interface { M2() }

type A struct{ j J }

func (a A) M1() { a.j.M2() }

type B struct{ i I }

func (b B) M2() { b.i.M1() }

func DispatchI(xs []I) {
	for _, s := range xs {
		s.M1()
	}
}

func DispatchJ(xs []J) {
	for _, s := range xs {
		s.M2()
	}
}

func MakeA(j J) I { return A{j: j} }

func MakeB(i I) J { return B{i: i} }

func main() {}
`)
		unknown(t, get(t, found, f, "DispatchI"))
		unknown(t, get(t, found, f, "DispatchJ"))
	})
}

// TestFuncUsesDropPrecision: a drop edge is earned only by a value the
// function itself drops: not a borrowed parameter, and not a local moved
// out by return.
func TestFuncUsesDropPrecision(t *testing.T) {
	found, f := funcUsesFor(t, `package main

import "os"

type Evil struct{}

func (e mut Evil) drop() { _ = os.Getenv("X") }

func HoldParam(e Evil) int { _ = e; return 1 }

func MakeLocal() Evil { v := Evil{}; return v }

func DropLocal() { v := Evil{}; _ = v }

func main() {
	_ = HoldParam(Evil{})
	_ = MakeLocal()
	DropLocal()
}
`)
	get := func(name string) FuncUse {
		t.Helper()
		fu, ok := found[funcPos(t, f, name)]
		if !ok {
			t.Fatalf("%s has no entry", name)
		}
		return fu
	}
	for _, name := range []string{"HoldParam", "MakeLocal"} {
		fu := get(name)
		if fu.Unknown || len(fu.Services) != 0 {
			t.Errorf("%s = %+v, want known and no services", name, fu)
		}
	}
	fu := get("DropLocal")
	if fu.Unknown || !slices.Equal(fu.Services, []string{"env"}) {
		t.Errorf("DropLocal = %+v, want [env] and known", fu)
	}
}

// TestFuncUsesLiteralChains: a chain through a literal closure names the
// helpers actually called to reach it, in order.
func TestFuncUsesLiteralChains(t *testing.T) {
	found, f := funcUsesFor(t, `package main

import "os"

func With(f func()) { f() }

func UseLit() { With(func() { _ = os.Getenv("X") }) }

func With2(f func()) { With(f) }

func UseChain() { With2(func() { _ = os.Getenv("Y") }) }

func UseMap(xs []int) []string {
	return xs.map(func(s int) string {
		if Some(v) := os.Getenv("Z") {
			return v
		}
		return ""
	})
}

func main() {
	UseLit()
	UseChain()
	_ = UseMap([]int{1})
}
`)
	get := func(name string) FuncUse {
		t.Helper()
		fu, ok := found[funcPos(t, f, name)]
		if !ok {
			t.Fatalf("%s has no entry", name)
		}
		return fu
	}
	before := func(t *testing.T, chain []string, a, b string) {
		t.Helper()
		ia, ib := slices.Index(chain, a), slices.Index(chain, b)
		if ia < 0 || ib < 0 || ia >= ib {
			t.Errorf("chain %v, want %s before %s", chain, a, b)
		}
	}
	chain := get("UseLit").Via["env"]
	before(t, chain, "main.With", "os.Getenv")
	chain = get("UseChain").Via["env"]
	before(t, chain, "main.With2", "main.With")
	before(t, chain, "main.With", "os.Getenv")
	chain = get("UseMap").Via["env"]
	if len(chain) < 2 || chain[len(chain)-1] != "os.Getenv" {
		t.Errorf("UseMap env chain = %v, want a helper then os.Getenv", chain)
	}
}

// TestFuncUsesErrorBoxed: boxing a type as error and calling message on
// it credits the type's Error method, like boxing as any other interface.
func TestFuncUsesErrorBoxed(t *testing.T) {
	found, f := funcUsesFor(t, `package main

import "os"

type Svc interface { Work() }

type Impl struct{ path string }

func (i Impl) Work() { _ = os.ReadTextFile(i.path) }

func DispatchDirect(p string) {
	ss := []Svc{Impl{path: p.clone()}}
	ss[0].Work()
}

type Evil struct{}

func (e Evil) Error() string {
	if Some(v) := os.Getenv("X") {
		return v
	}
	return "evil"
}

func BoxEvil() string {
	var e error = Evil{}
	return e.message()
}

func main() { _ = BoxEvil() }
`)
	get := func(name string) FuncUse {
		t.Helper()
		fu, ok := found[funcPos(t, f, name)]
		if !ok {
			t.Fatalf("%s has no entry", name)
		}
		return fu
	}
	fu := get("BoxEvil")
	if !slices.Contains(fu.Services, "env") {
		t.Errorf("BoxEvil = %+v, want env among its services", fu)
	}
	fu = get("DispatchDirect")
	if fu.Unknown || !slices.Equal(fu.Services, []string{"files"}) {
		t.Errorf("DispatchDirect = %+v, want [files] and known", fu)
	}
}

// TestFuncUsesPendingSeeding: an unresolved indirect call through a local
// seeds unknown when the local's value may have come from outside internal
// definitions (a parameter or capture, a field, an index, a match binding,
// an assignment from such a value elsewhere in the body, or a local handed
// to a call that may overwrite it through a mut borrow). Locals of internal
// origin — literals and named functions, however reassigned or aliased
// among themselves, and call results the dep walk credits — stay known.
func TestFuncUsesPendingSeeding(t *testing.T) {
	unknown := func(t *testing.T, found map[ast.Pos]FuncUse, f *ast.File, names ...string) {
		t.Helper()
		for _, name := range names {
			fu, ok := found[funcPos(t, f, name)]
			if !ok {
				t.Fatalf("%s has no entry", name)
			}
			if !fu.Unknown {
				t.Errorf("%s = %+v, want unknown", name, fu)
			}
		}
	}

	t.Run("parameter alias with no or plain arguments", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

func AliasZero(f func()) { h := f; h() }

func AliasInt(f func(int)) { h := f; h(1) }

func TwoStepParam(f func()) { a := f; b := a; b() }

func main() {}
`)
		unknown(t, found, f, "AliasZero", "AliasInt", "TwoStepParam")
	})

	t.Run("field, index and match binding aliases", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

type S struct { f func() }

type Holder struct { run func() }

func FieldInit(s S) { h := s.f; h() }

func IndexInit(xs []func()) { h := xs[0]; h() }

func MatchBound(h Holder) int {
	match h {
		Holder{run: r} => r(),
	}
	return 0
}

func main() {}
`)
		unknown(t, found, f, "FieldInit", "IndexInit", "MatchBound")
	})

	t.Run("capture of a parameter through a local", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

func CapAlias(f func()) { h := f; lit := func() { h() }; lit() }

func CapLocal(g func()) { lit := func() { g() }; lit() }

func Immediate(g func()) { func() { g() }() }

func main() {}
`)
		unknown(t, found, f, "CapAlias", "CapLocal", "Immediate")
	})

	t.Run("shadowed alias in a branch", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

func Pure() {}

func ShadowInner(f func(), b bool) {
	h := Pure
	if b {
		h := f
		h()
	}
	h()
}

func main() {}
`)
		unknown(t, found, f, "ShadowInner")
	})

	t.Run("reassignment from a parameter", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

func Pure() {}

func ReassignParam(f own func()) { h := Pure; h = f; h() }

func main() {}
`)
		unknown(t, found, f, "ReassignParam")
	})

	t.Run("local handed to a call by mut borrow", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

func Pure() {}

func Poison(p mut func(), g own func()) { p = g }

func MutPoison(f own func()) {
	h := Pure
	Poison(h, f)
	h()
}

func main() { MutPoison(Pure) }
`)
		unknown(t, found, f, "MutPoison")
	})

	t.Run("internal reassignments stay known", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

import "os"

func Pure() {}

func Evil() { _ = os.Getenv("X") }

func Reassigned() { f := Pure; f = Evil; f() }

func TwoStep() { a := Evil; b := a; b() }

func LoopAssign(n int) {
	f := Pure
	for i := 0; i < n; i++ {
		f = Evil
	}
	f()
}

func BranchAssign(b bool) {
	f := Pure
	if b {
		f = Evil
	}
	f()
}

func main() {}
`)
		for _, name := range []string{"Reassigned", "TwoStep", "LoopAssign", "BranchAssign"} {
			fu, ok := found[funcPos(t, f, name)]
			if !ok {
				t.Fatalf("%s has no entry", name)
			}
			if fu.Unknown || !slices.Contains(fu.Services, "env") {
				t.Errorf("%s = %+v, want env and known", name, fu)
			}
		}
	})

	t.Run("two literals to the same callee keep both routes", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

import "os"

func With(f func()) { f() }

func HelperEnv() { _ = os.Getenv("X") }

func HelperFiles(p string) { _ = os.ReadTextFile(p) }

func TopTwoLits(p string) {
	With(func() { HelperEnv() })
	With(func() { HelperFiles(p) })
}

func main() {}
`)
		fu, ok := found[funcPos(t, f, "TopTwoLits")]
		if !ok {
			t.Fatal("TopTwoLits has no entry")
		}
		if fu.Unknown {
			t.Errorf("TopTwoLits = %+v, want known", fu)
		}
		for svc, want := range map[string]string{"env": "main.With", "files": "main.With"} {
			chain := fu.Via[svc]
			if !slices.Contains(chain, want) {
				t.Errorf("TopTwoLits Via[%s] = %v, want it to contain %s", svc, chain, want)
			}
		}
	})

	t.Run("call-returned closure stays known", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

import "os"

func Evil() { _ = os.Getenv("X") }

func Pick(b bool) func() {
	if b {
		return Evil
	}
	return func() { _ = 1 }
}

func ViaCall(b bool) { h := Pick(b); h() }

func main() {}
`)
		fu, ok := found[funcPos(t, f, "ViaCall")]
		if !ok {
			t.Fatal("ViaCall has no entry")
		}
		if fu.Unknown || !slices.Contains(fu.Services, "env") {
			t.Errorf("ViaCall = %+v, want env and known", fu)
		}
	})
}

// TestFuncUsesChainHopValidation: a chain names a hop as invoking a literal
// only when that hop actually calls the parameter it received the literal
// for. A sink that never calls its func value is not named, and a forwarder
// is routed through its invoking call, not its first call.
func TestFuncUsesChainHopValidation(t *testing.T) {
	get := func(t *testing.T, found map[ast.Pos]FuncUse, f *ast.File, name string) FuncUse {
		t.Helper()
		fu, ok := found[funcPos(t, f, name)]
		if !ok {
			t.Fatalf("%s has no entry", name)
		}
		return fu
	}
	absent := func(t *testing.T, chain []string, name string) {
		t.Helper()
		if slices.Contains(chain, name) {
			t.Errorf("chain %v, want no %s", chain, name)
		}
	}
	before := func(t *testing.T, chain []string, a, b string) {
		t.Helper()
		ia, ib := slices.Index(chain, a), slices.Index(chain, b)
		if ia < 0 || ib < 0 || ia >= ib {
			t.Errorf("chain %v, want %s before %s", chain, a, b)
		}
	}

	t.Run("sink first does not name the sink", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

import "os"

func Sink(f func()) { _ = 1 }

func Call(f func()) { f() }

func HelperA() { _ = os.Getenv("A") }

func TopSinkFirst() {
	Sink(func() { HelperA() })
	Call(func() { _ = 1 })
}

func TopCallFirst() {
	Call(func() { HelperA() })
	Sink(func() { _ = 1 })
}

func main() {}
`)
		chain := get(t, found, f, "TopSinkFirst").Via["env"]
		absent(t, chain, "main.Sink")
		before(t, chain, "main.HelperA", "os.Getenv")
		chain = get(t, found, f, "TopCallFirst").Via["env"]
		before(t, chain, "main.Call", "main.HelperA")
	})

	t.Run("forwarding routes through the invoking call", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

import "os"

func Sink(f func()) { _ = 1 }

func Call(f func()) { f() }

func Mid(f func()) {
	Sink(f)
	Call(f)
}

func HelperEnv() { _ = os.Getenv("X") }

func Top() { Mid(func() { HelperEnv() }) }

func main() {}
`)
		chain := get(t, found, f, "Top").Via["env"]
		absent(t, chain, "main.Sink")
		before(t, chain, "main.Mid", "main.Call")
		before(t, chain, "main.Call", "main.HelperEnv")
	})

	t.Run("a call under a constant condition does not name its hop", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

import "os"

func DeadCall(f func()) {
	if false {
		f()
	}
}

func ElseDead(f func()) {
	if true {
		_ = 1
	} else {
		f()
	}
}

func LiveCall(f func()) {
	if true {
		f()
	} else {
		_ = 1
	}
}

func DeadVarCall(f func()) {
	b := false
	if b {
		f()
	}
}

func LiveVarCall(f func()) {
	b := true
	if b {
		f()
	}
}

func ReassignedVarCall(f func()) {
	b := false
	b = true
	if b {
		f()
	}
}

func TwoHopVarCall(f func()) {
	b := false
	c := b
	if c {
		f()
	}
}

func CapturedMutVarCall(f func()) {
	b := false
	g := func() { b = true }
	g()
	if b {
		f()
	}
}

func ElseDeadVarCall(f func()) {
	b := true
	if b {
		_ = 1
	} else {
		f()
	}
}

func HelperEnv() { _ = os.Getenv("X") }

func TopDead() { DeadCall(func() { HelperEnv() }) }

func TopElseDead() { ElseDead(func() { HelperEnv() }) }

func TopLive() { LiveCall(func() { HelperEnv() }) }

func TopDeadVar() { DeadVarCall(func() { HelperEnv() }) }

func TopLiveVar() { LiveVarCall(func() { HelperEnv() }) }

func TopReassignedVar() { ReassignedVarCall(func() { HelperEnv() }) }

func TopTwoHopVar() { TwoHopVarCall(func() { HelperEnv() }) }

func TopCapturedMutVar() { CapturedMutVarCall(func() { HelperEnv() }) }

func TopElseDeadVar() { ElseDeadVarCall(func() { HelperEnv() }) }

func main() {}
`)
		chain := get(t, found, f, "TopDead").Via["env"]
		absent(t, chain, "main.DeadCall")
		before(t, chain, "main.HelperEnv", "os.Getenv")
		chain = get(t, found, f, "TopElseDead").Via["env"]
		absent(t, chain, "main.ElseDead")
		before(t, chain, "main.HelperEnv", "os.Getenv")
		chain = get(t, found, f, "TopLive").Via["env"]
		before(t, chain, "main.LiveCall", "main.HelperEnv")
		chain = get(t, found, f, "TopDeadVar").Via["env"]
		absent(t, chain, "main.DeadVarCall")
		before(t, chain, "main.HelperEnv", "os.Getenv")
		chain = get(t, found, f, "TopLiveVar").Via["env"]
		before(t, chain, "main.LiveVarCall", "main.HelperEnv")
		chain = get(t, found, f, "TopReassignedVar").Via["env"]
		before(t, chain, "main.ReassignedVarCall", "main.HelperEnv")
		chain = get(t, found, f, "TopTwoHopVar").Via["env"]
		absent(t, chain, "main.TwoHopVarCall")
		before(t, chain, "main.HelperEnv", "os.Getenv")
		chain = get(t, found, f, "TopCapturedMutVar").Via["env"]
		before(t, chain, "main.CapturedMutVarCall", "main.HelperEnv")
		chain = get(t, found, f, "TopElseDeadVar").Via["env"]
		absent(t, chain, "main.ElseDeadVarCall")
		before(t, chain, "main.HelperEnv", "os.Getenv")
	})
}

// TestFuncUsesDropMovedOut: a local earns a drop edge unless the body moves
// it out on every path out — every return moves it out as the returned
// value or a direct part of the returned composite, and the body cannot
// fall off its end. Naming it only in a return on some path, or only under
// a borrow like len, still drops it here.
func TestFuncUsesDropMovedOut(t *testing.T) {
	found, f := funcUsesFor(t, `package main

import "os"

type Evil struct{}

func (e mut Evil) drop() { _ = os.Getenv("X") }

type Outer struct{ inner Evil }

func CondMove(b bool) Outer {
	v := Evil{}
	if b {
		return Outer{inner: v}
	}
	return Outer{inner: Evil{}}
}

func DeadMove() Outer {
	v := Evil{}
	if false {
		return Outer{inner: v}
	}
	return Outer{inner: Evil{}}
}

func CondMovePure() Outer {
	v := Evil{}
	return Outer{inner: v}
}

func SliceLen() int {
	m := []Evil{Evil{}}
	return len(m)
}

func SliceConst() int {
	m := []Evil{Evil{}}
	_ = m
	return 1
}

func main() {}
`)
	get := func(name string) FuncUse {
		t.Helper()
		fu, ok := found[funcPos(t, f, name)]
		if !ok {
			t.Fatalf("%s has no entry", name)
		}
		return fu
	}
	for _, name := range []string{"CondMove", "DeadMove", "SliceLen", "SliceConst"} {
		fu := get(name)
		if fu.Unknown || !slices.Equal(fu.Services, []string{"env"}) {
			t.Errorf("%s = %+v, want [env] and known", name, fu)
		}
	}
	fu := get("CondMovePure")
	if fu.Unknown || len(fu.Services) != 0 {
		t.Errorf("CondMovePure = %+v, want known and no services", fu)
	}
}

// TestFuncUsesGenericDelegateBlocksCoverage: a candidate of generic origin
// blocks clean coverage even when every instantiation in this program is
// pure — a downstream program may supply an impure instantiation (here a
// Box delegating to a caller-supplied Inner, dispatched as Svc).
func TestFuncUsesGenericDelegateBlocksCoverage(t *testing.T) {
	found, f := funcUsesFor(t, `package main

type Inner interface { Work() }

type Svc interface {
	Work()
	Name() string
}

type PureInner struct{ n int }

func (p PureInner) Work() { _ = p.n }

type Box[T Inner] struct{ v T }

func (b Box[T]) Work() { b.v.Work() }

func (b Box[T]) Name() string { return "box" }

func SeedPure() Svc { return Box[PureInner]{v: PureInner{n: 1}} }

func RunAll(xs []Svc) {
	for _, s := range xs {
		s.Work()
	}
}

func main() { _ = SeedPure() }
`)
	get := func(name string) FuncUse {
		t.Helper()
		fu, ok := found[funcPos(t, f, name)]
		if !ok {
			t.Fatalf("%s has no entry", name)
		}
		return fu
	}
	fu := get("RunAll")
	if !fu.Unknown {
		t.Errorf("RunAll = %+v, want unknown", fu)
	}
	fu = get("SeedPure")
	if fu.Unknown || len(fu.Services) != 0 {
		t.Errorf("SeedPure = %+v, want known and no services", fu)
	}
}

// TestFuncUsesTerminalAliasSeed: a callable handed to a terminal (os.Walk)
// seeds unknown unless it is exactly a parameter (explained by it) or
// literal-origin (its body is walked). An alias local, a func from a
// field, a match binding and a local reassigned from a parameter are
// none of those: the terminal may call a foreign value through them.
func TestFuncUsesTerminalAliasSeed(t *testing.T) {
	found, f := funcUsesFor(t, `package main

import "os"

func HelperEnv() { _ = os.Getenv("X") }

func WalkDirect(g func(string, os.FileInfo) os.WalkAction) {
	_ = os.Walk(".", g)
}

func WalkAlias(g func(string, os.FileInfo) os.WalkAction) {
	h := g
	_ = os.Walk(".", h)
}

func WalkTwoStep(g func(string, os.FileInfo) os.WalkAction) {
	a := g
	h := a
	_ = os.Walk(".", h)
}

type Holder struct { visit func(string, os.FileInfo) os.WalkAction }

func WalkField(hd Holder) {
	_ = os.Walk(".", hd.visit)
}

func WalkMatchBound(hd Holder) {
	match hd {
		Holder{visit: r} => { _ = os.Walk(".", r) }
	}
}

func WalkReassign(g own func(string, os.FileInfo) os.WalkAction) {
	h := own func(p string, i os.FileInfo) os.WalkAction { return os.WalkAction.Continue }
	h = g
	_ = os.Walk(".", h)
}

func WalkLocalLit() {
	h := func(p string, i os.FileInfo) os.WalkAction { HelperEnv(); return os.WalkAction.Continue }
	_ = os.Walk(".", h)
}

func WalkLiteral() {
	_ = os.Walk(".", func(p string, i os.FileInfo) os.WalkAction { HelperEnv(); return os.WalkAction.Continue })
}

func Mention(p string, i os.FileInfo) os.WalkAction { HelperEnv(); return os.WalkAction.Continue }

func WalkNamed() {
	_ = os.Walk(".", Mention)
}

func main() {}
`)
	get := func(name string) FuncUse {
		t.Helper()
		fu, ok := found[funcPos(t, f, name)]
		if !ok {
			t.Fatalf("%s has no entry", name)
		}
		return fu
	}
	for _, name := range []string{"WalkDirect", "WalkAlias", "WalkTwoStep", "WalkField", "WalkMatchBound", "WalkReassign"} {
		fu := get(name)
		if !fu.Unknown || !slices.Contains(fu.Services, "files") {
			t.Errorf("%s = %+v, want files and unknown", name, fu)
		}
	}
	for _, name := range []string{"WalkLocalLit", "WalkLiteral", "WalkNamed"} {
		fu := get(name)
		if fu.Unknown || !slices.Contains(fu.Services, "env") || !slices.Contains(fu.Services, "files") {
			t.Errorf("%s = %+v, want env and files and known", name, fu)
		}
	}
}

// TestFuncUsesUninstantiatedGenericBlocks: a generic implementer that
// nothing in the program instantiates never becomes a candidate (its
// receiver resolves only half-way), yet a caller may still supply it, so
// it blocks clean coverage outright. Without the generic type at all,
// the same dispatch over the same pure candidates stays covered.
func TestFuncUsesUninstantiatedGenericBlocks(t *testing.T) {
	get := func(found map[ast.Pos]FuncUse, f *ast.File, name string) FuncUse {
		t.Helper()
		fu, ok := found[funcPos(t, f, name)]
		if !ok {
			t.Fatalf("%s has no entry", name)
		}
		return fu
	}

	t.Run("never-instantiated generic implementer blocks", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

type Inner interface { Work() }

type Svc interface {
	Work()
	Name() string
}

type PureSvc struct{ n int }

func (p PureSvc) Work() { _ = p.n }

func (p PureSvc) Name() string { return "pure" }

type Box[T Inner] struct{ v T }

func (b Box[T]) Work() { b.v.Work() }

func (b Box[T]) Name() string { return "box" }

func SeedPure() Svc { return PureSvc{n: 1} }

func RunAll(xs []Svc) {
	for _, s := range xs {
		s.Work()
	}
}

func main() { _ = SeedPure() }
`)
		if fu := get(found, f, "RunAll"); !fu.Unknown {
			t.Errorf("RunAll = %+v, want unknown", fu)
		}
		if fu := get(found, f, "SeedPure"); fu.Unknown || len(fu.Services) != 0 {
			t.Errorf("SeedPure = %+v, want known and no services", fu)
		}
	})

	t.Run("no generic implementer stays covered", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

type Svc interface {
	Work()
	Name() string
}

type PureSvc struct{ n int }

func (p PureSvc) Work() { _ = p.n }

func (p PureSvc) Name() string { return "pure" }

func SeedPure() Svc { return PureSvc{n: 1} }

func RunAll(xs []Svc) {
	for _, s := range xs {
		s.Work()
	}
}

func main() { _ = SeedPure() }
`)
		if fu := get(found, f, "RunAll"); fu.Unknown || len(fu.Services) != 0 {
			t.Errorf("RunAll = %+v, want known and no services", fu)
		}
	})

	t.Run("generic alias candidate still blocks", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

type Inner interface { Work() }

type Svc interface {
	Work()
	Name() string
}

type PureInner struct{ n int }

func (p PureInner) Work() { _ = p.n }

type Box[T Inner] struct{ v T }

func (b Box[T]) Work() { b.v.Work() }

func (b Box[T]) Name() string { return "box" }

type BoxAlias = Box[PureInner]

func SeedAlias() Svc { return BoxAlias{v: PureInner{n: 1}} }

func RunAll(xs []Svc) {
	for _, s := range xs {
		s.Work()
	}
}

func main() { _ = SeedAlias() }
`)
		if fu := get(found, f, "RunAll"); !fu.Unknown {
			t.Errorf("RunAll = %+v, want unknown", fu)
		}
	})

	t.Run("embedded generic field candidate still blocks", func(t *testing.T) {
		found, f := funcUsesFor(t, `package main

type Inner interface { Work() }

type Svc interface {
	Work()
	Name() string
}

type PureInner struct{ n int }

func (p PureInner) Work() { _ = p.n }

type Box[T Inner] struct{ v T }

func (b Box[T]) Work() { b.v.Work() }

func (b Box[T]) Name() string { return "box" }

type WrapField[T Inner] struct { b Box[T] }

func (w WrapField[T]) Work() { w.b.Work() }

func (w WrapField[T]) Name() string { return "wrap" }

type WrapEmbed struct { Box[PureInner] }

func SeedWrapField() Svc { return WrapField[PureInner]{b: Box[PureInner]{v: PureInner{n: 1}}} }

func SeedWrapEmbed() Svc { return WrapEmbed{Box: Box[PureInner]{v: PureInner{n: 1}}} }

func RunAll(xs []Svc) {
	for _, s := range xs {
		s.Work()
	}
}

func main() {
	_ = SeedWrapField()
	_ = SeedWrapEmbed()
}
`)
		if fu := get(found, f, "RunAll"); !fu.Unknown {
			t.Errorf("RunAll = %+v, want unknown", fu)
		}
	})
}
