package reuse

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"slices"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/reclaim"
)

const keepableSrc = `package main

import "fmt"

type rec struct {
	n      int
	xs, ys []int
}

func fill(r *rec, i int) { r.n = i }

func main() {
	for i := 0; i < 3; i++ {
		var r rec
		fill(&r, i)
		fmt.Println(r.n, len(r.xs), len(r.ys))
	}
}
`

// The backend keeps the array of a field only if the shared decision allows it,
// whatever its own check of the source says.
func TestOnlyKeepableFieldsAreKept(t *testing.T) {
	t.Parallel()
	dir := writeModule(t, keepableSrc)
	prog, err := load.Load(load.Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		change func(keepable []string) []string
		want   []string
	}{
		{"both", func(k []string) []string { return k }, []string{"xs", "ys"}},
		{"one", func([]string) []string { return []string{"ys"} }, []string{"ys"}},
		{"none", func([]string) []string { return nil }, nil},
	} {
		set := reclaim.Build(prog, "test")
		changed := 0
		for i := range set.Plans {
			if p := &set.Plans[i]; p.Typed != nil && p.Typed.Shape == "record" {
				if tc.name == "both" && !slices.Equal(p.Typed.Keepable, []string{"xs", "ys"}) {
					t.Errorf("the plan allows %q", p.Typed.Keepable)
				}
				p.Typed.Keepable = tc.change(p.Typed.Keepable)
				changed++
			}
		}
		if changed == 0 {
			t.Fatal("no typed plan")
		}
		res, err := Transform(prog.Packages, Options{Typed: set})
		if err != nil {
			t.Fatal(err)
		}
		s := siteByVar(res, "r")
		if s == nil || !s.Transformed || !slices.Equal(s.RetainedFields, tc.want) {
			t.Errorf("%s: want a rewrite that keeps %q: %+v", tc.name, tc.want, s)
		}
	}
}

// Parentheses do not change what a use does with the array.
func TestFieldUseLooksThroughParentheses(t *testing.T) {
	for src, want := range map[string]bool{
		"_ = r.F[0]": true, "_ = (r.F[0])": true, "_ = (r.F[0]).a[1]": true, "r.F[0].n++": true,
		"_ = &r.F[0]": false, "_ = &(r.F[0])": false, "_ = &((r.F[0]))": false, "_ = &(r.F[0].n)": false,
		"_ = &(r.F[0]).n": false, "_ = (r.F[0].a)[:]": false, "_ = ((r.F[0]).a)[:1]": false,
		"(r.F[0]).keep()": false, "(r.F[0].keep)()": false, "use((r.F[0]))": true,
	} {
		text := "package p\ntype T struct{ n int; a [2]int }\nfunc (t *T) keep() {}\nfunc use(T) {}\nfunc f(r *struct{ F []T }) { " + src + " }\n"
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, "p.go", text, 0)
		if err != nil {
			t.Fatal(err)
		}
		info := &types.Info{Uses: map[*ast.Ident]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{}}
		if _, err := new(types.Config).Check("p", fset, []*ast.File{file}, info); err != nil {
			t.Fatalf("%s: %v", src, err)
		}
		found := false
		var stack []ast.Node
		ast.Inspect(file, func(n ast.Node) bool {
			if n == nil {
				stack = stack[:len(stack)-1]
				return true
			}
			stack = append(stack, n)
			if sel, ok := n.(*ast.SelectorExpr); ok && sel.Sel.Name == "F" {
				found = true
				if got := fieldUseOK(info, stack, false); got != want {
					t.Errorf("%s: %v, want %v", src, got, want)
				}
			}
			return true
		})
		if !found {
			t.Errorf("%s: no use of the field", src)
		}
	}
}

// A bound that the length's type cannot represent is declined. The rewrite
// would compare the two and not compile.
func TestRetentionBoundFitsTheLength(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	dir := writeModule(t, `package main

import "fmt"

func main() {
	for i := int32(1); i < 4; i++ {
		signed := make([]byte, i)
		signed[0]++
		unsigned := make([]byte, uint32(i))
		unsigned[0]++
		wide := make([]byte, int64(i))
		wide[0]++
		plain := make([]byte, int(i))
		plain[0]++
		fmt.Println(signed[0], unsigned[0], wide[0], plain[0])
	}
}
`)
	prog, err := load.Load(load.Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	stock := runProgram(t, dir, "")
	for _, tc := range []struct {
		bound int
		want  string // the variables that are rewritten
	}{
		{1<<31 - 1, "signed unsigned wide plain"},
		{1 << 31, "unsigned wide plain"},
		{1<<32 - 1, "unsigned wide plain"},
		{1 << 32, "wide plain"},
	} {
		res, err := Transform(prog.Packages, Options{Plans: reclaim.Build(prog, "test"), MaxRetain: tc.bound})
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, s := range res.Sites {
			if s.Transformed {
				got = append(got, s.Var)
			} else if !strings.HasPrefix(s.Reason, "retention_bound_exceeds_length_type:") {
				t.Errorf("bound %d: %+v", tc.bound, s)
			}
		}
		if strings.Join(got, " ") != tc.want {
			t.Errorf("bound %d: rewritten %q, want %q", tc.bound, got, tc.want)
		}
		if out := runProgram(t, dir, overlayFor(t, res)); out != stock {
			t.Errorf("bound %d: rewritten output %q, stock %q", tc.bound, out, stock)
		}
	}
}
