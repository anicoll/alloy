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

// promoted is a loop that hands its buffer to a method of base, two embedded
// fields below meter. side is embedded next to it and has no method.
const promoted = `package main

type base struct{ n int }

func (b *base) take(p []byte) { b.n += len(p) }

type (
	middle struct{ base }
	side   int
	meter  struct {
		*middle
		side
	}
)

func loop(m *meter, n int) {
	for range n {
		b := make([]byte, n)
		m.take(b)
	}
}

func main() { loop(&meter{middle: &middle{}}, 3) }
`

// Which declarations of a test file change what the loop calls. The programs in
// testdata/ownership171 show that the ones that do change what a test sees.
func TestCalleesOfTheTestBuild(t *testing.T) {
	t.Parallel()
	const change = loopown.TestFilesChangeCallee
	for _, tc := range []struct {
		name, want string
		files      map[string]string
	}{
		{"no test files", "", nil},
		{"on the type of the call", change, map[string]string{"a_test.go": "package main\n\nfunc (*meter) take(p []byte) {}\n"}},
		{"on a type in between", change, map[string]string{"a_test.go": "package main\n\nfunc (m middle) take(p []byte) {}\n"}},
		{"on a type beside the path", change, map[string]string{"a_test.go": "package main\n\nfunc (side) take(p []byte) {}\n"}},
		{"through aliases that a test file declares", change, map[string]string{
			"a_test.go": "package main\n\nfunc (m two) take(p []byte) {}\n",
			"b_test.go": "package main\n\ntype (\n\tone = *meter\n\ttwo = one\n)\n",
		}},
		{"under a build constraint", change, map[string]string{"a_test.go": "//go:build extra\n\npackage main\n\nfunc (*meter) take(p []byte) {}\n"}},
		{"a test file that does not parse", change, map[string]string{"a_test.go": "package main\n\nfunc {\n"}},
		{"a builtin of the loop", change, map[string]string{"a_test.go": "package main\n\nvar make = 1\n"}},
		{"a builtin that only the rewrite uses", change, map[string]string{"a_test.go": "package main\n\nfunc cap() {}\n"}},
		{"another method and another builtin", "", map[string]string{"a_test.go": "package main\n\nfunc (*meter) Take(p []byte) {}\n\nfunc min() {}\n"}},
		{"on a type of the test file", "", map[string]string{"a_test.go": "package main\n\ntype fake struct{ *meter }\n\nfunc (fake) take(p []byte) {}\n"}},
		{"in the external test package", "", map[string]string{"a_test.go": "package main_test\n\ntype meter struct{}\n\nfunc (*meter) take(p []byte) {}\n\nfunc make() {}\n"}},
		{"in files that go ignores", "", map[string]string{
			"_a_test.go":         "package main\n\nfunc (*meter) take(p []byte) {}\n",
			"testdata/a_test.go": "package main\n\nfunc (*meter) take(p []byte) {}\n",
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			files := map[string]string{"go.mod": "module example.com/p\n\ngo 1.24\n", "main.go": promoted}
			for name, src := range tc.files {
				files[name] = src
			}
			for name, src := range files {
				p := filepath.Join(dir, name)
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(src), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			prog, err := load.Load(load.Options{Dir: dir})
			if err != nil {
				t.Fatal(err)
			}
			ctx := analysis.Build(prog)
			asked := false
			for _, s := range ctx.AllocSites() {
				if _, ok := s.Instr.(*ssa.MakeSlice); !ok {
					continue
				}
				asked = true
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
			if !asked {
				t.Error("no make was analysed")
			}
		})
	}
}
