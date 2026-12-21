package nativetransform

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/testexec"
)

// clauseShapes are the statement positions a statement can sit in. %s is the
// statement under test; every shape executes it exactly once.
var clauseShapes = map[string]string{
	"plain":          "%s",
	"block":          "{\n%s\n}",
	"if":             "if one == 1 {\n%s\n}",
	"else":           "if one == 0 {\n} else {\n%s\n}",
	"else_if":        "if one == 0 {\n} else if one == 1 {\n%s\n}",
	"for":            "for i := 0; i < one; i++ {\n%s\n}",
	"range":          "for range []int{0} {\n%s\n}",
	"switch_case":    "switch one {\ncase 1:\n%s\n}",
	"switch_default": "switch {\ndefault:\n%s\n}",
	"fallthrough":    "switch one {\ncase 1:\nfallthrough\ncase 2:\n%s\n}",
	"typeswitch":     "switch v := any(one).(type) {\ncase int:\n_ = v\n%s\n}",
	"select_default": "select {\ndefault:\n%s\n}",
	"select_recv":    "select {\ncase <-ready:\n%s\n}",
	"labeled_for":    "L:\nfor {\n%s\nif one == 1 {\nbreak L\n}\ncontinue L\n}",
	"labeled_range":  "L:\nfor range []int{0} {\n%s\ncontinue L\n}",
	"labeled_switch": "L:\nswitch {\ndefault:\n%s\nbreak L\n}",
	"labeled_select": "L:\nselect {\ndefault:\n%s\nbreak L\n}",
	"labeled_block":  "L:\n{\n%s\n}\nif one == 0 {\ngoto L\n}",
	"labeled_stmt":   "if one == 0 {\ngoto L\n}\nL:\n%s",
	"func_lit":       "func() {\n%s\n}()",
	"deferred_lit":   "func() {\ndefer func() {\n%s\n}()\n}()",
	"nested":         "if one == 1 {\nfor i := 0; i < one; i++ {\nswitch {\ndefault:\n%s\n}\n}\n}",
	"case_lit":       "switch {\ncase func() bool {\n%s\nreturn true\n}():\n}",
}

// clauseOps are the statements under test with the events one execution must
// produce.
var clauseOps = map[string]struct {
	stmt string
	want map[string]int
}{
	"go":   {"wg.Add(1)\ngo func() {\nwg.Done()\n}()\nwg.Wait()", map[string]int{"spawn": 1, "start": 1, "signal": 1, "wait": 1}},
	"send": {"ch <- 0", map[string]int{"signal": 1}},
	"lock": {"mu.Lock()\nmu.Unlock()", map[string]int{"wait": 1, "signal": 1}},
}

var eventKind = regexp.MustCompile(`(?m)^ALLOY EVENT: \d+ \d+ (\S+) `)

// runInstrumented transforms src, then compiles and runs the result against
// this module's runtime and returns its report.
func runInstrumented(t *testing.T, src string) (*TransformResult, string) {
	t.Helper()
	opts := DefaultOptions()
	opts.Filename = "main.go"
	res := Transform([]byte(src), opts)
	if len(res.Errors) > 0 {
		t.Fatalf("transform: %v", res.Errors)
	}
	// Inside the module, so the runtime import resolves.
	dir, err := os.MkdirTemp(".", "_clauses")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	file := filepath.Join(dir, "main.go")
	if err := os.WriteFile(file, res.Code, 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := testexec.Command("go", "run", file).CombinedOutput()
	if err != nil {
		t.Fatalf("instrumented program: %v\n%s\n%s", err, out, res.Code)
	}
	return res, string(out)
}

func TestSynchronizationInEveryStatementPosition(t *testing.T) {
	// events runs one shape around stmt and counts the events by kind.
	events := func(t *testing.T, wrap, stmt string) (map[string]int, string) {
		_, out := runInstrumented(t, "package main\n\nimport \"sync\"\n\nfunc main() {\none := 1\nvar wg sync.WaitGroup\nvar mu sync.Mutex\nch := make(chan int, 2)\nready := make(chan int)\nclose(ready)\n"+
			fmt.Sprintf(wrap, stmt)+"\n_, _, _, _, _ = one, &wg, &mu, ch, ready\n}\n")
		got := map[string]int{}
		for _, m := range eventKind.FindAllStringSubmatch(out, -1) {
			got[m[1]]++
		}
		return got, out
	}
	for shape, wrap := range clauseShapes {
		t.Run(shape, func(t *testing.T) {
			t.Parallel()
			// The shape's own events (its setup and select receive).
			base, _ := events(t, wrap, "_ = one")
			for op, c := range clauseOps {
				t.Run(op, func(t *testing.T) {
					got, out := events(t, wrap, c.stmt)
					for kind, n := range c.want {
						if got[kind]-base[kind] != n {
							t.Errorf("%s events = %d, want %d\n%s", kind, got[kind]-base[kind], n, out)
						}
					}
				})
			}
		})
	}
}

// Clause-local allocations and terminating clauses must still compile.
func TestClauseBodiesCompile(t *testing.T) {
	runInstrumented(t, `package main

func pick(n int) int {
	s := []byte{1}
	switch {
	case n > 0:
		b := make([]byte, 1)
		var p *int
		p = new(int)
		return int(b[0]) + *p + int(s[0])
	default:
		b := make([]byte, 1)
		b[0] = 1
		panic("unreachable")
	}
}

func typed(x any) int {
	switch x.(type) {
	case int:
		b := make([]byte, 1)
		if len(b) > 0 {
			return 1
		} else {
			return 2
		}
	default:
		return 0
	}
}

func main() {
	var out []byte
	switch {
	default:
		out = make([]byte, 1)
	}
	ch := make(chan int, 1)
	func() {
		defer close(ch)
	}()
	_, _ = pick(len(out)), typed(1)
}
`)
}

// Positions the instrumentation cannot observe must be named, not silent.
func TestUnobservedPositionsAreGaps(t *testing.T) {
	for name, c := range map[string]struct{ stmt, want string }{
		"if_init_send":    {"if ch <- 0; true {\n}", "init or post statement"},
		"switch_init":     {"switch mu.Lock(); {\n}", "init or post statement"},
		"for_post_close":  {"for i := 0; i < 1; close(ch) {\ni++\n}", "init or post statement"},
		"else_if_init":    {"if false {\n} else if ch <- 0; true {\n}", "init or post statement"},
		"init_alloc":      {"if c := make([]byte, 1); c != nil {\n}", "init or post statement"},
		"cond_access":     {"if b[0] == 0 {\n}", "statement header"},
		"case_access":     {"switch {\ncase b[0] == 0:\n}", "statement header"},
		"for_cond_access": {"for b[0] != 0 {\n}", "statement header"},
		"defer_lock":      {"defer mu.Lock()", "deferred"},
	} {
		t.Run(name, func(t *testing.T) {
			res := Transform([]byte("package main\nimport \"sync\"\nfunc main() {\nvar mu sync.Mutex\nb := make([]byte, 1)\nch := make(chan int, 2)\n"+c.stmt+"\n_, _, _ = &mu, b, ch\n}\n"), DefaultOptions())
			if !strings.Contains(strings.Join(res.Unsupported, "\n"), c.want) {
				t.Errorf("gaps %q do not mention %q", res.Unsupported, c.want)
			}
		})
	}
}

// Function literals in package-level initializers are instrumented too.
func TestPackageLevelFuncLitIsInstrumented(t *testing.T) {
	_, out := runInstrumented(t, "package main\n\nvar ch = make(chan int, 1)\n\nvar send = func() {\nch <- 0\n}\n\nfunc main() {\nsend()\n}\n")
	if !strings.Contains(out, " signal ") {
		t.Errorf("no send event:\n%s", out)
	}
}
