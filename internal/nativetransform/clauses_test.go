package nativetransform

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/testexec"
)

// clauseShapes are the positions a statement can sit in. %s is the statement
// under test; every shape executes it exactly once.
var clauseShapes = map[string]string{
	"plain":          "%s",
	"block":          "{\n%s\n}",
	"if":             "if one == 1 {\n%s\n}",
	"else_if":        "if one == 0 {\n} else if one == 1 {\n%s\n}",
	"range":          "for range []int{0} {\n%s\n}",
	"switch_case":    "switch one {\ncase 1:\n%s\n}",
	"switch_default": "switch {\ndefault:\n%s\n}",
	"fallthrough":    "switch one {\ncase 1:\nfallthrough\ncase 2:\n%s\n}",
	"typeswitch":     "switch v := any(one).(type) {\ncase int:\n_ = v\n%s\n}",
	"select_default": "select {\ndefault:\n%s\n}",
	"select_recv":    "select {\ncase <-ready:\n%s\n}",
	"labeled_for":    "L:\nfor {\n%s\nif one == 1 {\nbreak L\n}\ncontinue L\n}",
	"labeled_range":  "L:\nfor range list() {\n%s\ncontinue L\n}",
	"labeled_switch": "L:\nswitch {\ndefault:\n%s\nbreak L\n}",
	"labeled_select": "L:\nselect {\ndefault:\n%s\nbreak L\n}",
	"func_lit":       "func() {\n%s\n}()",
	"deferred_lit":   "func() {\ndefer func() {\n%s\n}()\n}()",
	"nested":         "if one == 1 {\nfor i := 0; i < one; i++ {\nswitch {\ndefault:\n%s\n}\n}\n}",
	"lit_in_clause":  "switch {\ndefault:\nfunc() {\n%s\n}()\n}",
	"case_lit":       "switch {\ncase func() bool {\n%s\nreturn true\n}():\n}",
}

// runInstrumented transforms src, then builds and runs the result against
// this module's runtime. It returns the report.
func runInstrumented(t *testing.T, src string) (*TransformResult, string) {
	t.Helper()
	opts := DefaultOptions()
	opts.Filename = "main.go"
	res := Transform([]byte(src), opts)
	if len(res.Errors) > 0 {
		t.Fatalf("transform: %v", res.Errors)
	}
	// Inside the module, so that the runtime import resolves.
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
	if err != nil || !strings.Contains(string(out), ReportSentinel) {
		t.Fatalf("instrumented program: %v\n%s\n%s", err, out, res.Code)
	}
	return res, string(out)
}

// program builds one source file from named function bodies, and remembers
// which lines belong to which, so that one build covers them all.
type program struct {
	src   strings.Builder
	main  strings.Builder
	names []string
	start map[string]int
}

func newProgram(header string) *program {
	p := &program{start: map[string]int{}}
	p.src.WriteString("package main\n" + header + "\n")
	return p
}

func (p *program) add(name, setup, body string) {
	p.names = append(p.names, name)
	p.start[name] = strings.Count(p.src.String(), "\n") + 1
	fmt.Fprintf(&p.src, "func f%d() {\n%s\n%s\n}\n", len(p.names), setup, body)
	fmt.Fprintf(&p.main, "f%d()\n", len(p.names))
}

func (p *program) String() string {
	return p.src.String() + "func main() {\n" + p.main.String() + "}\n"
}

// at returns the function a source line belongs to.
func (p *program) at(line int) string {
	owner := ""
	for _, n := range p.names {
		if p.start[n] <= line {
			owner = n
		}
	}
	return owner
}

var (
	eventLine  = regexp.MustCompile(`(?m)^ALLOY EVENT: \d+ \d+ (\S+) \d+ main\.go:(\d+)$`)
	accessedAt = regexp.MustCompile(`(?m)^ALLOY LIFETIME VIOLATION: use_after_free .*; accessed at main\.go:(\d+);`)
)

func atoi(s string) int { n, _ := strconv.Atoi(s); return n }

// Every synchronization operation is stamped exactly once wherever it sits.
func TestSynchronizationInEveryStatementPosition(t *testing.T) {
	const setup = "one := 1\nvar wg sync.WaitGroup\nvar mu sync.Mutex\nch := make(chan int, 2)\nready := make(chan int)\nclose(ready)\n_, _, _, _, _ = one, &wg, &mu, ch, ready"
	ops := map[string]struct {
		stmt string
		want map[string]int
	}{
		"none": {"_ = one", nil},
		"go":   {"wg.Add(1)\ngo func() {\nwg.Done()\n}()\nwg.Wait()", map[string]int{"signal": 1, "wait": 1}},
		"send": {"ch <- 0", map[string]int{"signal": 1}},
		"lock": {"mu.Lock()\nmu.Unlock()", map[string]int{"wait": 1, "signal": 1}},
	}
	p := newProgram("import \"sync\"\nfunc list() []int { return []int{0} }")
	for _, shape := range slices.Sorted(maps.Keys(clauseShapes)) {
		for op, c := range ops {
			p.add(shape+"/"+op, setup, fmt.Sprintf(clauseShapes[shape], c.stmt))
		}
	}
	_, out := runInstrumented(t, p.String())
	// Goroutine events carry no position: one per shape.
	for _, kind := range []string{"spawn", "start"} {
		if n := len(regexp.MustCompile(`(?m)^ALLOY EVENT: \d+ \d+ `+kind+` `).FindAllString(out, -1)); n != len(clauseShapes) {
			t.Errorf("%d %s events, want %d", n, kind, len(clauseShapes))
		}
	}
	got := map[string]map[string]int{}
	for _, m := range eventLine.FindAllStringSubmatch(out, -1) {
		f := p.at(atoi(m[2]))
		if got[f] == nil {
			got[f] = map[string]int{}
		}
		got[f][m[1]]++
	}
	for shape := range clauseShapes {
		for op, c := range ops {
			for kind, n := range c.want {
				// Less what the shape itself does (its setup and select receive).
				if d := got[shape+"/"+op][kind] - got[shape+"/none"][kind]; d != n {
					t.Errorf("%s/%s: %d %s events, want %d", shape, op, d, kind, n)
				}
			}
		}
	}
}

// An access after release is caught wherever it sits.
func TestUseAfterReleaseInEveryStatementPosition(t *testing.T) {
	const setup = "one := 1\nready := make(chan int)\nclose(ready)\n_, _ = one, ready\nb := make([]byte, 4)\nc := b[1:]"
	uses := map[string]string{
		"read":      "_ = c[0]",
		"write":     "c[0] = 1",
		"argument":  "use(c)",
		"new_alias": "d := c\nd[0] = 1",
		"shadow":    "{\nc := c\n_ = c[0]\n}",
	}
	p := newProgram("func list() []int { return []int{0} }\nfunc use(b []byte) { _ = b }")
	for shape, wrap := range clauseShapes {
		for use, stmt := range uses {
			body := fmt.Sprintf(wrap, stmt)
			p.add(shape+"/"+use+"/released", setup, "b = nil\n"+body)
			p.add(shape+"/"+use+"/live", setup, body)
		}
	}
	_, out := runInstrumented(t, p.String())
	caught := map[string]bool{}
	for _, m := range accessedAt.FindAllStringSubmatch(out, -1) {
		caught[p.at(atoi(m[1]))] = true
	}
	for _, name := range p.names {
		if want := strings.HasSuffix(name, "/released"); caught[name] != want {
			// Shadowing outside a clause is not this file's concern.
			if strings.Contains(name, "/shadow/") && !hasClauseShape(name) {
				continue
			}
			t.Errorf("%s: use after release reported = %v, want %v", name, caught[name], want)
		}
	}
}

func hasClauseShape(name string) bool {
	shape, _, _ := strings.Cut(name, "/")
	return regexp.MustCompile(`switch|select|fallthrough|labeled|nested|clause|case`).MatchString(shape)
}

// correctClauses are correct uses of storage and names in clauses. Each must
// build and report nothing. Those whose release cannot be placed have a gap.
var correctClauses = map[string]struct {
	body string
	gap  string
}{
	"local":              {"switch {\ndefault:\nb := make([]byte, 1)\nb[0] = 1\nuse(b)\n}", ""},
	"local_var":          {"switch {\ndefault:\nvar b = make([]byte, 1)\nuse(b)\n}", ""},
	"local_nil":          {"switch {\ndefault:\nb := make([]byte, 1)\nuse(b)\nb = nil\n}", ""},
	"local_append":       {"switch {\ndefault:\nvar s []int\ns = append(s, 1)\nsink += s[0]\n}", ""},
	"scalar_result":      {"switch {\ndefault:\nb := make([]int, 1)\nsink = sum(b)\n}", ""},
	"two_clauses":        {"for i := range 2 {\nswitch i {\ncase 0:\nx := make([]int, 1)\nuse2(x)\ncase 1:\nx := 7\nsink += x\n}\n}", ""},
	"shadow_int":         {"b := make([]byte, 1)\nswitch {\ndefault:\nb := 1\nsink += b\n}\nuse(b)", ""},
	"shadow_guard":       {"b := make([]byte, 1)\nvar x any = sink\nswitch b := x.(type) {\ncase int:\nsink = b\n}\nuse(b)", ""},
	"shadow_header":      {"b := make([]byte, 1)\nswitch b := sink; b {\ncase 0:\nsink += b\n}\nuse(b)", ""},
	"shadow_const":       {"b := make([]byte, 1)\nswitch {\ndefault:\nconst b = 1\nsink += b\n}\nuse(b)", ""},
	"shadow_param":       {"b := make([]byte, 1)\nswitch {\ndefault:\nfunc(b int) { sink += b }(1)\n}\nuse(b)", ""},
	"shadow_builtin":     {"switch {\ndefault:\nlen := 1\nsink += len\n}", ""},
	"later_name":         {"b := make([]byte, 1)\nswitch {\ndefault:\nd := b\nuse(d)\n}\nd := 1\nsink += d", ""},
	"field_name":         {"b := make([]byte, 1)\nn := 1\nswitch {\ndefault:\nv := pair{n: n}\nsink += v.n\nw := map[int]int{n: 1}\nsink += w[1]\n}\nuse(b)", ""},
	"field_vs_local":     {"switch {\ndefault:\nbuf := box{}\nn := buf.b\nsink += len(n)\n}", ""},
	"outer_assigned":     {"var b []byte\nswitch {\ndefault:\nb = make([]byte, 1)\n}\nuse(b)", ""},
	"outer_pointer":      {"for range 2 {\nvar p *pair\nswitch {\ndefault:\np = new(pair)\n}\np.n++\n}", ""},
	"outer_in_block":     {"for range 2 {\nvar p *pair\nif sink >= 0 {\np = &pair{}\n}\nswitch {\ncase p != nil:\np.n++\n}\n}", ""},
	"buried":             {"switch {\ndefault:\nn := sum([]int{1, 2})\nsink += n\n}", ""},
	"struct_value":       {"switch {\ndefault:\nv := pair{n: 1}\nv.n++\nsink += v.n\n}", ""},
	"alias_nil":          {"b := make([]byte, 1)\nswitch {\ndefault:\nx := b\nx = nil\n_ = x\n}\nuse(b)", ""},
	"loop_label":         {"rows := [][]int{{1}, {2}}\nouter:\nfor _, r := range rows {\nfor _, v := range r {\nif v == 1 {\ncontinue outer\n}\nbreak outer\n}\n}", ""},
	"goroutine_outlives": {"var wg sync.WaitGroup\nswitch {\ndefault:\nb := make([]byte, 1)\nwg.Add(1)\ngo func() {\ndefer wg.Done()\nb[0] = 1\n}()\n}\nwg.Wait()", "may still be in use"},
	"exit_program":       {"switch {\ndefault:\nb := make([]byte, 1)\nif sink < 0 {\nos.Exit(1)\n}\nuse(b)\n}", "its scope can be left early"},
	"exit_helper":        {"switch {\ndefault:\nb := make([]byte, 1)\nif sink < 0 {\nfatal()\n}\nuse(b)\n}", "its scope can be left early"},
	"library_method":     {"l := list.New()\nswitch {\ndefault:\nb := make([]byte, 1)\nl.PushBack(b)\n}\nuse(l.Front().Value.([]byte))", "may still be in use"},
	"cloned":             {"switch {\ndefault:\nb := bytes.Repeat([]byte{7}, 4)\nsink += int(b[0])\n}", "did not allocate"},
	"outer_mixed":        {"p := &kept2\nswitch {\ncase sink < 0:\np = new(pair)\n}\np.n++", "did not allocate"},
	"short_last_line":    {"k := 1\nb := make([]byte, 1)\nn := 0\nn = k\nuse(b)\nswitch n {\ncase 1:\nsink++\n}", ""},
	"returned_alias":     {"f := func() []byte {\nswitch {\ndefault:\nb := make([]byte, 1)\nx := b\nreturn x\n}\n}\nuse(f())", "may still be in use"},
	"array_top_level":    {"a := [2]int{1, 2}\na[0]++\nsink += a[1]\np := &[2]int{1, 2}\nsink += p[0]", ""},
	"array_of_slices":    {"a := [2][]byte{make([]byte, 1)}\nb := a[0]\na[0] = nil\nb[0] = 2", "an array element holds an allocation"},
	"array_of_slices2":   {"switch {\ndefault:\na := [2][]byte{make([]byte, 1)}\nsink += len(a[0])\n}", "an array element holds an allocation"},
	"array_value":        {"switch {\ndefault:\na := [2]int{1, 2}\nsink += a[0]\nq := four{1}\nsink += q[0]\nfunc(a [2]int) { sink += a[1] }(a)\n}", ""},
	"field_vs_package":   {"shared = make([]byte, 1)\nshared = nil\nvar h holder\nswitch {\ndefault:\ns := h.shared\nv := holder{shared: s}\nsink += len(v.shared)\n}", ""},
	"type_over_var":      {"b := make([]byte, 1)\nswitch {\ndefault:\ntype b []int\ny := b{1}\nz := b(y)\nsink += z[0]\n}\nuse(b)", ""},
	"type_in_clause":     {"switch {\ndefault:\ntype b struct{ b int }\nv := &b{b: 1}\nsink += v.b\n}", ""},
	"goroutine":          {"done := make(chan int)\nswitch {\ndefault:\nb := make([]byte, 1)\ngo func() {\nb[0] = 1\ndone <- 1\n}()\n<-done\nuse(b)\n}", "may still be in use"},
	"terminating":        {"sink += pick(1) + pick(2)", "its scope can be left early"},
	"exit_break":         {"switch {\ndefault:\nb := make([]byte, 1)\nif sink >= 0 {\nbreak\n}\nuse(b)\n}", "its scope can be left early"},
	"exit_continue":      {"for range 2 {\nswitch {\ndefault:\nb := make([]byte, 1)\nif sink >= 0 {\ncontinue\n}\nuse(b)\n}\n}", "its scope can be left early"},
	"exit_label":         {"L:\nfor {\nswitch {\ndefault:\nb := make([]byte, 1)\nfor sink >= 0 {\nbreak L\n}\nuse(b)\n}\n}", "its scope can be left early"},
	"inner_break":        {"switch {\ndefault:\nb := make([]byte, 1)\nfor {\nbreak\n}\nuse(b)\n}", ""},
	"outlives":           {"var out []byte\nswitch {\ndefault:\nb := make([]byte, 1)\nout = b\n}\nuse(out)", "may still be in use"},
	"outlives_slice":     {"var out []byte\nswitch {\ndefault:\nb := make([]byte, 2)\nc := b[1:]\nout = c\n}\nuse(out)", "may still be in use"},
	"outlives_call":      {"var out []byte\nswitch {\ndefault:\nb := make([]byte, 2)\nout = same(b)\n}\nuse(out)", "may still be in use"},
	"outlives_field":     {"var out box\nswitch {\ndefault:\nb := make([]byte, 2)\nout.b = b\n}\nuse(out.b)", "may still be in use"},
	"outlives_list":      {"var out [][]byte\nswitch {\ndefault:\nb := make([]byte, 2)\nout = append(out, b)\n}\nuse(out[0])", "may still be in use"},
	"outlives_addr":      {"var out *int\nswitch {\ndefault:\nb := make([]int, 2)\nout = &b[1]\n}\nsink += *out", "may still be in use"},
	"outlives_lit":       {"var out func()\nswitch {\ndefault:\nb := make([]byte, 2)\nout = func() { use(b) }\n}\nout()", "may still be in use"},
	"outlives_recv":      {"var out *pair\nswitch {\ndefault:\np := new(pair)\nout = p.self()\n}\nout.n++", "may still be in use"},
	"callee_keeps":       {"switch {\ndefault:\nb := make([]byte, 2)\nkeep(b)\n}\nuse(kept.b)", "may still be in use"},
	"method_keeps":       {"var a adder\nswitch {\ndefault:\nb := make([]byte, 2)\na.add(b)\n}\nuse(a.all[0])", "may still be in use"},
	"method_reads":       {"switch {\ndefault:\np := new(pair)\np.inc()\nsink += p.n\n}", ""},
	"library_reads":      {"switch {\ndefault:\nb := make([]byte, 2)\nsink += len(fmt.Sprint(b))\n}", ""},
	"returned":           {"r := built(1)\nsink += r[0]\ng := grown(1)\nsink += g[0]", ""},
	"deferred":           {"switch {\ndefault:\nb := make([]byte, 2)\ndefer use(b)\n}", "may still be in use"},
	"return_call":        {"sink += total(1)", "may still be in use"},
	"mixed_owner":        {"b := make([]byte, 1)\nswitch {\ndefault:\nc := b\nif sink < 0 {\nc = make([]byte, 1)\n}\nuse(c)\n}\nuse(b)", "did not allocate"},
	"package_var":        {"switch {\ndefault:\ntable = make([]byte, 1)\n}\nuse(table)", "a package variable"},
	"param":              {"func(p *pair) {\nswitch {\ndefault:\np = new(pair)\n}\np.n++\n}(nil)", "parameter or statement header"},
	"select_value":       {"ch := make(chan []int, 1)\nch <- []int{1}\nselect {\ncase s := <-ch:\ns = append(s, 2)\nsink += s[1]\n}", "parameter or statement header"},
	"guard_append":       {"switch v := any([]int{1}).(type) {\ncase []int:\nv = append(v, 2)\nsink += v[1]\n}", "parameter or statement header"},
}

const clauseHelpers = `
import (
	"bytes"
	"container/list"
	"fmt"
	"os"
	"sync"
)

var kept2 pair

func fatal() { fmt.Println("fatal"); os.Exit(1) }
func (a *adder) PushBack(b any) { sink++ }
var sink int
var table []byte

type pair struct{ n int }
type box struct{ b []byte }

type adder struct{ all [][]byte }

type four [4]int
type holder struct{ shared []byte }

var shared []byte
var kept box

func (a *adder) add(b []byte) { a.all = append(a.all, b) }
func (p *pair) inc()          { p.n++ }
func keep(b []byte)           { kept.b = b }
func built(n int) []int {
	switch n {
	case 1:
		b := make([]int, 1)
		b[0] = n
		return b
	}
	return nil
}
func grown(n int) []int {
	switch n {
	case 1:
		var b []int
		b = append(b, n)
		return b
	}
	return nil
}
func (p *pair) self() *pair { return p }
func use(b []byte)          { _ = b[0:] }
func use2(b []int)          { sink += b[0] }
func same(b []byte) []byte  { return b }
func sum(b []int) int {
	t := 0
	for _, v := range b {
		t += v
	}
	return t
}
func total(n int) int {
	switch n {
	case 1:
		b := make([]int, 1)
		return sum(b)
	}
	return 0
}
func pick(n int) int {
	switch n {
	case 1:
		b := []int{1}
		if b[0] == 1 {
			return 1
		} else {
			return 2
		}
	case 2:
		return 3
	default:
		b := []int{1}
		panic(b[0])
	}
}
`

func TestCorrectClausesReportNothing(t *testing.T) {
	p := newProgram(clauseHelpers)
	for _, name := range slices.Sorted(maps.Keys(correctClauses)) {
		p.add(name, "", correctClauses[name].body)
	}
	_, out := runInstrumented(t, p.String())
	for l := range strings.Lines(out) {
		if strings.HasPrefix(l, "ALLOY LIFETIME VIOLATION") {
			t.Errorf("violation in correct code: %s", l)
		}
	}
	if t.Failed() {
		for i, n := range p.names {
			t.Logf("f%d (line %d) is %s", i+1, p.start[n], n)
		}
	}
}

func TestUnplacedClauseReleasesAreGaps(t *testing.T) {
	for name, c := range correctClauses {
		p := newProgram(clauseHelpers)
		p.add("only", "", "")
		base := Transform([]byte(p.String()), DefaultOptions())
		p = newProgram(clauseHelpers)
		p.add("only", "", c.body)
		res := Transform([]byte(p.String()), DefaultOptions())
		gaps := strings.Join(res.Unsupported, "\n")
		if c.gap != "" && !strings.Contains(gaps, "not checked") {
			t.Errorf("%s: gaps %q do not say the release is not checked", name, gaps)
		}
		if c.gap != "" && !strings.Contains(gaps, c.gap) {
			t.Errorf("%s: gaps %q do not say %q", name, gaps, c.gap)
		}
		if c.gap == "" && res.Unobserved != base.Unobserved {
			t.Errorf("%s: unexpected gaps %q", name, gaps)
		}
		if strings.Contains(gaps, "__alloy_v") {
			t.Errorf("%s: internal name in gaps %q", name, gaps)
		}
	}
}

// A function whose names cannot be made unique keeps its clauses unobserved.
func TestUnscopedClausesAreNamedGaps(t *testing.T) {
	for name, c := range map[string]struct{ body, want string }{
		"goto":        {"if n > 1 {\ngoto end\n}\nswitch {\ndefault:\nch <- 0\n}\nend:\nn++", "switch clause: not observed (the function uses goto)"},
		"goto_label":  {"L:\nfor {\nch <- 0\nif n == 0 {\nbreak L\n}\ngoto L\n}", "labeled statement: not observed (the function uses goto)"},
		"literal_key": {"switch {\ndefault:\nv := other.T{n: n}\nn := 1\nch <- n\n_ = v\n}", "switch clause: not observed (a composite literal key n"},
	} {
		src := "package main\nimport \"other\"\nfunc main() {\nn := 0\nch := make(chan int, 2)\n" + c.body + "\n}\n"
		res := Transform([]byte(src), DefaultOptions())
		if len(res.Errors) > 0 {
			t.Fatal(res.Errors)
		}
		if !strings.Contains(strings.Join(res.Unsupported, "\n"), c.want) || res.Unobserved == 0 {
			t.Errorf("%s: gaps %q do not say %q", name, res.Unsupported, c.want)
		}
	}
}

// A release after a terminating statement would stop the program building.
func TestReleaseAfterTerminatingStatement(t *testing.T) {
	runInstrumented(t, `package main

func ifs(n int) int {
	b := make([]int, 1)
	if n == 1 {
		return b[0]
	} else {
		return 2
	}
}

func panics(n int) int {
	b := make([]int, 1)
	panic(b[n])
}

func loops() int {
	b := make([]int, 1)
	for {
		if b[0] == 0 {
			return 1
		}
	}
}

func main() {
	defer func() { _ = recover() }()
	_ = ifs(1) + loops() + panics(0)
}
`)
}

// A receive statement whose operand contains a call has no position after it
// is rewritten. It must still be instrumented.
func TestReceiveStatementIsInstrumented(t *testing.T) {
	_, out := runInstrumented(t, `package main

func run(f func()) chan int {
	c := make(chan int, 1)
	f()
	c <- 1
	return c
}

func main() {
	b := make([]byte, 4)
	c := b
	b = nil
	<-run(func() {
		c[0] = 2
	})
	switch {
	default:
	}
}
`)
	if !accessedAt.MatchString(out) {
		t.Errorf("no use after free:\n%s", out)
	}
}

// Unique names are longer than the originals, which must not move where a
// statement ends: the release planned for line 8 follows that line.
func TestRenamingKeepsStatementEnds(t *testing.T) {
	opts := DefaultOptions()
	opts.Filename = "main.go"
	opts.Plan = []PlannedRelease{{File: "main.go", AllocLine: 5, AllocCol: 7, ReleaseLine: 8, AllocFunc: "main", ReleaseFunc: "main"}}
	res := Transform([]byte("package main\n\nfunc main() {\n\tk := 1\n\tb := make([]byte, 4)\n\tn := 0\n\tn = k\n\tprintln(b[0])\n\tswitch n {\n\tcase 1:\n\t}\n}\n"), opts)
	code := string(res.Code)
	if use, rel := strings.Index(code, "println(b"), strings.Index(code, "ReleaseValue(b"); rel < use || use < 0 {
		t.Errorf("release before the last use:\n%s", code)
	}
}

// A literal's field key is not a variable, even when the type is declared
// elsewhere or is an alias for a type syntax does not resolve.
func TestLiteralKeysAreNotReads(t *testing.T) {
	res := Transform([]byte(`package main

type T = U
type U = V
type V struct{ buf []byte }

func f() {
	buf := make([]byte, 1)
	println(buf[0])
}

func main() {
	d := &T{buf: make([]byte, 2)}
	d.buf[0] = 1
	switch {
	default:
		e := &T{buf: make([]byte, 2)}
		e.buf[0] = 1
	}
	f()
}
`), DefaultOptions())
	code := string(res.Code)
	if i := strings.Index(code, "func main"); i < 0 || strings.Contains(code[i:], "(buf,") {
		t.Errorf("a field key is read as a variable:\n%s", code)
	}
}

// Finding the functions that end the program must stay linear in the calls.
func TestDeepCallChain(t *testing.T) {
	var src strings.Builder
	src.WriteString("package main\n\nfunc main() {\n\tswitch {\n\tdefault:\n\t\tb := make([]byte, 1)\n\t\tf0(0)\n\t\tb[0] = 1\n\t}\n}\n")
	for i := range 200 {
		fmt.Fprintf(&src, "\nfunc f%d(n int) {\n\tf%d(n)\n\tf%d(n + 1)\n}\n", i, i+1, i+1)
	}
	src.WriteString("\nfunc f200(n int) { panic(n) }\n")
	res := Transform([]byte(src.String()), DefaultOptions())
	if !slices.ContainsFunc(res.Unsupported, func(g string) bool { return strings.Contains(g, "b not checked: its scope can be left early") }) {
		t.Errorf("no early-exit gap: %q", res.Unsupported)
	}
}

// The result of a call may be new storage whatever literal it is given, so an
// array argument must not make the call look free of allocations.
func TestArrayArgumentIsStillAnAllocation(t *testing.T) {
	const clone = "\n\nfunc clone(a [2]byte) []byte { return append([]byte(nil), a[:]...) }\n"
	for name, body := range map[string]string{
		"define": "b := clone([2]byte{65, 66})\n\tc := b\n\tb = nil\n\tprintln(c[0])",
		"global": "g = clone([2]byte{65, 66})\n\tc := g\n\tg = nil\n\tprintln(c[0])",
		"var":    "var b = clone([2]byte{65, 66})\n\tc := b\n\tb = nil\n\tprintln(c[0])",
	} {
		if _, out := runInstrumented(t, "package main\n\nvar g []byte\n\nfunc main() {\n\t"+body+"\n}"+clone); !accessedAt.MatchString(out) {
			t.Errorf("%s: no use after free:\n%s", name, out)
		}
	}
	res := Transform([]byte("package main\n\nfunc main() {\n\tswitch {\n\tdefault:\n\t\tb := clone([2]byte{65, 66})\n\t\tprintln(b[0])\n\t}\n}"+clone), DefaultOptions())
	if res.Unobserved == 0 {
		t.Errorf("clause: no gap: %q", res.Unsupported)
	}
}
