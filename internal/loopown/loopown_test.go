package loopown_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/tools/go/ssa"

	"github.com/anicoll/alloy/internal/analysis"
	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/loopown"
	"github.com/anicoll/alloy/internal/ownership"
)

const generic = `
type text interface{ ~string | ~[]byte }

type log[T text] struct{ lines []T }

func (l *log[T]) run(n int) {
	func() {
		for i := range n {
			b := make([]byte, n)
			b[0] = byte(i)
			l.lines = append(l.lines, T(string(b)))
		}
	}()
}

type runner interface{ run(int) }
`

// Every function that runs a loop's source must have been analysed, however it
// is reached.
func TestEveryInstantiationIsAnalysed(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, pattern, want string
		files               map[string]string
	}{
		{"static calls reach every instance", ".", "", map[string]string{
			"main.go": "package main\n" + generic + "func main() { new(log[string]).run(2); new(log[[]byte]).run(2) }\n",
		}},
		{"an instance only behind an interface", ".", loopown.InstantiationNotAnalysed, map[string]string{
			"main.go": "package main\n" + generic + "func main() { new(log[string]).run(2); var r runner = new(log[[]byte]); r.run(2) }\n",
		}},
		{"local types of the same name", ".", loopown.InstantiationNotAnalysed, map[string]string{
			"main.go": "package main\n" + generic + `
func a() { type t string; new(log[t]).run(2) }
func b() runner { type t []byte; return new(log[t]) }
func main() { a(); b().run(2) }
`,
		}},
		{"a library alone", ".", ownership.CallersNotAnalysed, map[string]string{
			"lib.go": "package lib\n" + generic + "func F() { new(log[string]).run(2) }\n",
		}},
		{"a library with its program", "./...", "", map[string]string{
			"lib/lib.go": "package lib\n" + generic + "func F() { new(log[string]).run(2) }\n",
			"main.go":    "package main\n\nimport \"example.com/p/lib\"\n\nfunc main() { lib.F() }\n",
		}},
		{"a test uses another instance", ".", loopown.TestsNotAnalysed, map[string]string{
			"main.go":      "package main\n" + generic + "func main() { new(log[string]).run(2) }\n",
			"main_test.go": "package main\n\nimport \"testing\"\n\nfunc TestLog(t *testing.T) { new(log[[]byte]).run(2) }\n",
		}},
		{"a test uses the same instance", ".", "", map[string]string{
			"main.go":      "package main\n" + generic + "func main() { new(log[string]).run(2) }\n",
			"main_test.go": "package main\n\nimport \"testing\"\n\nfunc TestLog(t *testing.T) { new(log[string]).run(2) }\n",
		}},
		{"an instance named only for reflection", ".", loopown.InstantiationNotAnalysed, map[string]string{
			"main.go": "package main\n\nimport \"reflect\"\n" + generic + "func main() { new(log[string]).run(2); println(reflect.TypeFor[log[[]byte]]().NumField()) }\n",
		}},
		{"an instance named only in a field that reflection reaches", ".", loopown.InstantiationNotAnalysed, map[string]string{
			"main.go": "package main\n\nimport \"reflect\"\n" + generic + "type box struct{ m map[int]func() []*log[[]byte] }\n\nfunc main() { new(log[string]).run(2); println(reflect.TypeOf(box{}).NumField()) }\n",
		}},
		{"an instance that a dependency calls", ".", loopown.InstantiationNotAnalysed, map[string]string{
			"dep/dep.go": "package dep\n\nfunc All[T interface{ Run(int) }](t T) { t.Run(2) }\n",
			"main.go": "package main\n\nimport \"example.com/p/dep\"\n" + generic +
				"func (l *log[T]) Run(n int) { l.run(n) }\n\nfunc main() { new(log[string]).run(2); dep.All(new(log[[]byte])) }\n",
		}},
		{"an instance held by a type of a dependency", ".", loopown.InstantiationNotAnalysed, map[string]string{
			"dep/dep.go": "package dep\n\ntype Box[T interface{ Run(int) }] struct{ v T }\n\nfunc (b *Box[T]) Do() { b.v.Run(2) }\n",
			"main.go": "package main\n\nimport \"example.com/p/dep\"\n" + generic +
				"func (l *log[T]) Run(n int) { l.run(n) }\n\nfunc main() { new(log[string]).run(2); new(dep.Box[*log[[]byte]]).Do() }\n",
		}},
		{"an instance as a function value", ".", loopown.InstantiationNotAnalysed, map[string]string{
			"dep/dep.go": "package dep\n\nfunc Call(f func(int)) { f(2) }\n",
			"main.go":    "package main\n\nimport \"example.com/p/dep\"\n" + generic + "func main() { new(log[string]).run(2); dep.Call(new(log[[]byte]).run) }\n",
		}},
		{"instances that differ in a tag", ".", loopown.InstantiationNotAnalysed, map[string]string{
			"main.go": "package main\n\nimport \"reflect\"\n" + `
type list[T any] struct{ n int }

func (l *list[T]) Run(n int) (s string) {
	for range n {
		b := make([]byte, n)
		s += string(b)
	}
	return s
}

func main() {
	new(list[struct{ A int }]).Run(2)
	reflect.ValueOf(new(list[struct{ A int ` + "`x`" + ` }])).Method(0)
}
`,
		}},
		{"a local type of two instances of a generic function", ".", loopown.InstantiationNotAnalysed, map[string]string{
			"main.go": `package main

type list[T any] struct{ last T }

func (l *list[T]) run(n int) (s string) {
	for range n {
		b := make([]byte, n)
		s += string(b)
	}
	return s
}

type w[T any] struct{}

func (w[T]) Do() {
	type t struct{ v T }
	new(list[t]).run(2)
}

func main() {
	w[int]{}.Do()
	var x interface{ Do() } = w[[]byte]{}
	x.Do()
}
`,
		}},
		// The two types are defined alike, and a type switch tells them apart.
		{"a test uses another instance through a local type that mentions no parameter", ".", loopown.TestsNotAnalysed, map[string]string{
			"main.go": `package main

type list[T any] struct{ last T }

func (l *list[T]) run(n int) (s string) {
	for range n {
		b := make([]byte, n)
		s += string(b)
	}
	return s
}

func local[T any]() string {
	type t struct{ n int }
	return new(list[t]).run(2)
}

func main() { println(local[int]()) }
`,
			"main_test.go": "package main\n\nimport \"testing\"\n\nfunc TestLocal(t *testing.T) { local[string]() }\n",
		}},
		{"a test uses the same instance through a local type that mentions no parameter", ".", "", map[string]string{
			"main.go": `package main

type list[T any] struct{ last T }

func (l *list[T]) run(n int) (s string) {
	for range n {
		b := make([]byte, n)
		s += string(b)
	}
	return s
}

func local[T any]() string {
	type t struct{ n int }
	return new(list[t]).run(2)
}

func main() { println(local[int]()) }
`,
			"main_test.go": "package main\n\nimport \"testing\"\n\nfunc TestLocal(t *testing.T) { local[int]() }\n",
		}},
		{"a test uses another instance through a local type", ".", loopown.TestsNotAnalysed, map[string]string{
			"main.go": `package main

type list[T any] struct{ last T }

func (l *list[T]) run(n int) (s string) {
	for range n {
		b := make([]byte, n)
		s += string(b)
	}
	return s
}

func local[T any]() string {
	type t struct{ v T }
	return new(list[t]).run(2)
}

func main() { println(local[int]()) }
`,
			"main_test.go": "package main\n\nimport \"testing\"\n\nfunc TestLocal(t *testing.T) { local[[]byte]() }\n",
		}},
		{"local types that a line directive puts in one place", ".", loopown.InstantiationNotAnalysed, map[string]string{
			"main.go": "package main\n" + generic + `
func a() {
//line x.go:1:1
	type t string
	new(log[t]).run(2)
}

func b() runner {
//line x.go:1:1
	type t []byte
	return new(log[t])
}

func main() { a(); b().run(2) }
`,
		}},
		{"a second program that is not loaded", "./a ./lib", ownership.CallersNotAnalysed, map[string]string{
			"lib/lib.go": "package lib\n" + generic + "func F() { new(log[string]).run(2) }\n",
			"a/main.go":  "package main\n\nimport \"example.com/p/lib\"\n\nfunc main() { lib.F() }\n",
			"b/main.go":  "package main\n\nimport \"example.com/p/lib\"\n\nfunc main() { lib.F() }\n",
		}},
		{"another package that only imports it indirectly", "./a ./lib ./mid", ownership.CallersNotAnalysed, map[string]string{
			"lib/lib.go": "package lib\n" + generic + "func F() { new(log[string]).run(2) }\n",
			"mid/mid.go": "package mid\n\nimport \"example.com/p/lib\"\n\nfunc F() { lib.F() }\n",
			"a/main.go":  "package main\n\nimport \"example.com/p/mid\"\n\nfunc main() { mid.F() }\n",
			"b/main.go":  "package main\n\nimport \"example.com/p/mid\"\n\nfunc main() { mid.F() }\n",
		}},
		{"a test of another package", "./a ./lib", ownership.CallersNotAnalysed, map[string]string{
			"lib/lib.go":      "package lib\n" + generic + "func F() { new(log[string]).run(2) }\n",
			"a/main.go":       "package main\n\nimport \"example.com/p/lib\"\n\nfunc main() { lib.F() }\n",
			"other/o.go":      "package other\n",
			"other/o_test.go": "package other_test\n\nimport (\n\t\"testing\"\n\n\t\"example.com/p/lib\"\n)\n\nfunc TestF(t *testing.T) { lib.F() }\n",
		}},
		{"another program that does not use it", "./a ./lib", "", map[string]string{
			"lib/lib.go": "package lib\n" + generic + "func F() { new(log[string]).run(2) }\n",
			"a/main.go":  "package main\n\nimport \"example.com/p/lib\"\n\nfunc main() { lib.F() }\n",
			"b/main.go":  "package main\n\nfunc main() {}\n",
		}},
		{"no type parameters", ".", "", map[string]string{
			"lib.go": "package lib\n\nfunc F(n int) (s string) { for range n { b := make([]byte, n); s += string(b) }; return }\n",
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			tc.files["go.mod"] = "module example.com/p\n\ngo 1.24\n"
			for name, src := range tc.files {
				p := filepath.Join(dir, name)
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(src), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			prog, err := load.Load(load.Options{Dir: dir, Patterns: strings.Fields(tc.pattern)})
			if err != nil {
				t.Fatal(err)
			}
			ctx := analysis.Build(prog)
			asked := 0
			for _, s := range ctx.AllocSites() {
				if _, ok := s.Instr.(*ssa.MakeSlice); !ok {
					continue
				}
				asked++
				ans := loopown.For(ctx).Allocation(s, ownership.Bytes, "replace-make-with-reuse",
					ownership.Obligation{Name: ownership.NotLoopCarried, Proof: "test"})
				var got []string
				for _, b := range ans.Open {
					got = append(got, b.Name)
				}
				if s := strings.Join(got, ","); s != tc.want || ans.Decision.Authorised() != (tc.want == "") {
					t.Errorf("open blockers %q, authorised %v; want %q", s, ans.Decision.Authorised(), tc.want)
				}
			}
			if asked == 0 {
				t.Error("no make was analysed")
			}
		})
	}
}
