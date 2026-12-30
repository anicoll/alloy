package check

import (
	"slices"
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
}
