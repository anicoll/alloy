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
			prog, err := load.Load(load.Options{Dir: dir, Patterns: []string{tc.pattern}})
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
				ans := loopown.For(ctx).Allocation(s, ownership.Bytes, "replace-make-with-reuse")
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
