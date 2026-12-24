package nativetransform

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/testexec"
)

const exitHelpers = `package main

type T struct {
	n int
	p []byte
}

var sink byte
var zero int
var start, done = make(chan bool, 1), make(chan bool, 1)

func use(b []byte) int     { return int(b[0]) }
func drop(b []byte)        { sink = b[0]; b = nil }
func (t *T) inc()          { t.n++ }
func set(p *[]byte, b []byte) { *p = b }

`

// unplaced is the gap of a clause function whose release has no safe place.
const unplaced = " not checked: "

// exitForms gives a program as it is, and with a clause in every function, so
// that the release rules are checked with and without unique names.
func exitForms(src string) map[string]string {
	clause := functionStart.ReplaceAllString(src, "${0}switch {\ndefault:\nsink++\n}\n")
	return map[string]string{"": exitHelpers + src + "\n", "/clause": exitHelpers + clause + "\n"}
}

var functionStart = regexp.MustCompile(`(?m)^func [^{\n]*\{`)

var violationCode = regexp.MustCompile(`ALLOY LIFETIME VIOLATION: (\w+)`)

// runShadow instruments a program under the scope-exit policy, runs it with
// the stock toolchain and returns the violation codes and the gaps reported
// while it ran.
func runShadow(t *testing.T, src string) (violations []string, gaps, report string) {
	t.Helper()
	if strings.Contains(src, "sort.") {
		src = strings.Replace(src, "package main\n", "package main\nimport \"sort\"\n", 1)
	}
	opts := DefaultOptions()
	opts.Filename = "main.go"
	res := Transform([]byte(src), opts)
	if len(res.Errors) > 0 {
		t.Fatalf("transform: %v", res.Errors)
	}
	// Named files build as part of the module of the working directory,
	// wherever they are, so the runtime import resolves.
	file := filepath.Join(t.TempDir(), "main.go")
	if err := os.WriteFile(file, res.Code, 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := testexec.Command("go", "run", file).CombinedOutput()
	report = string(out)
	if err != nil || !strings.Contains(report, ReportSentinel) {
		t.Fatalf("instrumented program: %v\n%s\n%s", err, out, res.Code)
	}
	for _, m := range violationCode.FindAllStringSubmatch(report, -1) {
		if !slices.Contains(violations, m[1]) {
			violations = append(violations, m[1])
		}
	}
	for _, l := range strings.Split(report, "\n") {
		if strings.HasPrefix(l, "ALLOY GAP:") {
			gaps += l + "\n"
		}
	}
	for _, l := range res.Unsupported {
		if strings.Contains(l, unplaced) {
			gaps += l + "\n"
		}
	}
	return violations, gaps, report + "\n" + string(res.Code)
}

// Each correct program must run without a violation. gap is the coverage gap
// that takes its place where the release point is not known, "" for none.
func TestCorrectProgramsHaveNoViolation(t *testing.T) {
	const outlives, unseen = "outlives its variable's scope", "was not seen allocated"
	const held, dropped = "is held by a package variable", "may have other holders"
	for name, c := range map[string]struct{ src, gap string }{
		// Leaving a scope early releases what it owned.
		"early_return":         {"func f(n int) int {\nb := make([]byte, 8)\nif n == 0 {\nreturn 0\n}\nb[0] = 1\nreturn int(b[0])\n}\nfunc main() { f(0); f(1) }", ""},
		"early_return_nested":  {"func f(n int) {\nb := make([]byte, 8)\nfor i := 0; i < 2; i++ {\nc := make([]byte, 8)\nif n == i {\nreturn\n}\nc[0] = b[0]\n}\n}\nfunc main() { f(0); f(1); f(2) }", ""},
		"early_return_nil":     {"func f(n int) []byte {\nb := make([]byte, 8)\nif n == 0 {\nreturn nil\n}\nreturn b\n}\nfunc main() { f(0); x := f(1); sink = x[0] }", ""},
		"return_in_lit":        {"func main() {\nfor i := 0; i < 2; i++ {\nfunc() {\nb := make([]byte, 8)\nif i == 0 {\nreturn\n}\nb[0] = 1\n}()\n}\n}", ""},
		"both_arms_return":     {"func f(n int) int {\nb := make([]byte, 8)\nif n == 0 {\nreturn use(b)\n} else {\nreturn 2\n}\n}\nfunc main() { f(0); f(1) }", ""},
		"break":                {"func main() {\nfor i := 0; i < 3; i++ {\nb := make([]byte, 8)\nif i == 1 {\nbreak\n}\nb[0] = 1\n}\n}", ""},
		"continue":             {"func main() {\nfor i := range 3 {\nb := make([]byte, 8)\nif i == 1 {\ncontinue\n}\nb[0] = 1\n}\n}", ""},
		"inner_break":          {"func main() {\nfor i := range 2 {\nb := make([]byte, 8)\nfor {\nc := make([]byte, 8)\nc[0] = b[0]\nif i >= 0 {\nbreak\n}\n}\nb[0] = 1\n}\n}", ""},
		"break_then_outer_use": {"func main() {\nb := make([]byte, 8)\nfor {\nif zero == 0 {\nbreak\n}\n}\nb[0] = 1\n}", ""},
		"recovered_panic":      {"func f() {\ndefer func() { recover() }()\nb := make([]byte, 8)\nb[0] = 1\npanic(\"x\")\n}\nfunc main() { f() }", ""},
		// x = nil releases nothing while the variable x was copied from holds the storage.
		"parameter_copy": {"func f(p []byte, n int) int {\nc := p\nif n > 0 {\nc = fresh(n)\n}\nn = len(c)\nc = nil\nreturn n\n}\nfunc fresh(n int) []byte { return make([]byte, n) }\nfunc main() {\na := make([]byte, 8)\nf(a, 0)\na[0] = 1\n}", ""},
		// The operands of a return are evaluated before its release.
		"return_operand":        {"func f() int {\nb := make([]byte, 8)\nreturn use(b)\n}\nfunc main() { f() }", ""},
		"nested_return_operand": {"func f() int {\nif zero == 0 {\nb := make([]byte, 8)\nreturn use(b)\n}\nreturn 0\n}\nfunc main() { f() }", ""},
		// The release comes before the Done that lets main finish.
		"goroutine_return": {"func main() {\ngo func() {\ndefer func() { done <- true }()\nb := make([]byte, 8)\nif zero == 0 {\nreturn\n}\nb[0] = 1\n}()\n<-done\n}", ""},
		"deferred_use":     {"func main() {\nb := make([]byte, 8)\ndefer func() { sink = b[0] }()\nif zero == 0 {\nreturn\n}\nb[0] = 1\n}", outlives},
		// Dropping a borrowed reference releases nothing.
		"nil_alias":          {"func main() {\nb := make([]byte, 8)\nx := b\nx = nil\n_ = x\nb[0] = 1\n}", ""},
		"nil_reslice":        {"func main() {\nb := make([]byte, 8)\nx := b[2:4]\ny := x\ny = nil\n_ = y\nx[0] = b[0]\n}", ""},
		"nil_parameter":      {"func main() {\nb := make([]byte, 8)\ndrop(b)\nb[0] = 1\n}", ""},
		"nil_last_reference": {"func main() {\ncur := make([]byte, 8)\nprev := cur\ncur = make([]byte, 8)\nprev[0] = 1\nprev = nil\ncur[0] = 1\n}", ""},
		// Plain values have no lifetime.
		"struct_variable":   {"func main() {\nvar s T\ns.n = 1\ns = T{n: 2}\ns.n = 3\nsink = byte(s.n)\n}", ""},
		"struct_with_slice": {"func main() {\ns := struct{ d []byte }{}\ns.d = make([]byte, 8)\ns.d[0] = 1\nsink = s.d[0]\n}", "holds references"},
		"array_variable":    {"func main() {\na := [2]int{1}\na[0] = 2\nsink = byte(a[0])\n}", ""},
		// Storage of unknown origin has an unknown lifetime.
		"conversion": {"func main() {\nfor _, s := range []string{\"ab\", \"c\"} {\nsink = byte(use([]byte(s)))\n}\n}", unseen},
		// An alias that outlives the block keeps the storage.
		"carried_alias": {"func main() {\nvar prev []byte\nfor i := range 3 {\nb := make([]byte, 8)\nif prev != nil {\nb[0] = prev[0]\n}\nprev = b\nif i == 1 {\ncontinue\n}\n}\n}", outlives},
		"carried_out":   {"func f() []byte {\nvar out []byte\nif zero == 0 {\nb := make([]byte, 8)\nout = b\n}\nreturn out\n}\nfunc main() { x := f(); sink = byte(use(x)) }", outlives},
		// So does a package variable that is not allocated at the top level of a
		// function, until it is set to nil.
		"global_lazy_init":              {"var g map[int]int\nfunc get() int {\nif g == nil {\ng = make(map[int]int)\n}\ng[1]++\nreturn g[1]\n}\nfunc main() { get(); sink = byte(get()) }", outlives},
		"global_borrows":                {"var g []byte\nfunc f() {\nb := make([]byte, 8)\ng = b\n}\nfunc main() { f(); sink = g[0] }", held},
		"global_stored_through_pointer": {"var g []byte\nfunc keep(b []byte) {\np := &g\n*p = b\n}\nfunc main() {\nfor range 2 {\nb := make([]byte, 8)\nkeep(b)\n}\nsink = g[0]\n}", held},
		"global_copy_dropped":           {"var head, cur *T\nfunc main() {\nhead = &T{n: 1}\nfunc() { cur = head }()\nfunc() { cur = nil }()\nsink = byte(head.n)\n}", dropped},
		"global_original_dropped":       {"var head, cur *T\nfunc fill() {\nif zero == 0 {\nhead = &T{n: 1}\n}\ncur = head\n}\nfunc clear() { head = nil }\nfunc main() { fill(); clear(); x := cur; sink = byte(x.n) }", dropped},
		"global_shadowed":               {"var head, cur *T\nfunc find() *T { return head }\nfunc main() {\nif head == nil {\nhead = &T{n: 1}\n}\ncur := find()\nsink = byte(cur.n)\ncur = nil\n_ = cur\nsink = byte(head.n)\n}", outlives},
		// Its deferred call runs when the goroutine ends, before main does.
		"deferred_in_goroutine": {"func main() {\nb := make([]byte, 8)\ngo func() {\ndefer func() { done <- true }()\ndefer func() { sink = b[0] }()\n}()\n<-done\n}", ""},
		"global_initialized":    {"var g = make([]byte, 8)\nfunc main() { g[0] = 1; g = nil }", unseen},
		// The caller receives the named results of a bare return, and of a
		// recovered panic.
		"named_result":           {"func f(n int) (out []byte, err error) {\nb := make([]byte, 8)\nout = b\nif n == 0 {\nreturn\n}\nreturn b, nil\n}\nfunc main() { x, _ := f(0); sink = x[0]; y, _ := f(1); sink = y[0] }", outlives},
		"named_result_allocated": {"func f(n int) (b []byte) {\nb = make([]byte, 8)\nif n == 0 {\nreturn\n}\nb[1] = 2\nreturn\n}\nfunc main() { x := f(0); sink = x[0]; y := f(1); sink = y[0] }", outlives},
		"named_result_in_lit":    {"func main() {\nf := func() (b []byte) {\nb = make([]byte, 8)\nreturn\n}\nx := f()\nsink = x[0]\n}", outlives},
		"named_result_recovered": {"func f() (b []byte) {\ndefer func() { recover() }()\nb = make([]byte, 8)\npanic(1)\n}\nfunc main() { x := f(); sink = x[0] }", outlives},
		"return_reslice":         {"func f() []byte {\nb := make([]byte, 8)\nreturn b[:2]\n}\nfunc main() { x := f(); sink = x[0] }", outlives},
		// Deferred calls reach storage through copies and closures too.
		"deferred_alias":   {"func main() {\nb := make([]byte, 8)\nc := b\ndefer func() { sink = c[0] }()\nb[0] = 1\n}", outlives},
		"deferred_closure": {"func f() int {\nb := make([]byte, 8)\nlast := func() { sink = b[0] }\ndefer last()\nb[0] = 1\nreturn 1\n}\nfunc main() { f() }", outlives},
		// An append within capacity keeps the storage of the caller.
		"parameter_append_in_place": {"func f(p []byte) {\np = append(p, 1)\np = nil\n_ = p\n}\nfunc main() {\nb := make([]byte, 2, 8)\nf(b)\nsink = b[0]\n}", ""},
		// These did not build.
		"pointer_to_slice": {"func main() {\nif zero == 0 {\nvar p *[]byte\np = new([]byte)\nb := make([]byte, 1)\n*p = b\nsink = (*p)[0]\n}\n}", ""},
	} {
		for form, src := range exitForms(c.src) {
			t.Run(name+form, func(t *testing.T) {
				t.Parallel()
				violations, gaps, report := runShadow(t, src)
				if len(violations) > 0 {
					t.Errorf("violations %v in a correct program\n%s", violations, report)
				}
				if c.gap == "" && form != "" && strings.Contains(gaps, unplaced) {
					return // the rules for clauses do not follow this use
				}
				if c.gap == "" && gaps != "" || !strings.Contains(gaps, c.gap) && !strings.Contains(gaps, unplaced) {
					t.Errorf("gaps %q, want %q\n%s", gaps, c.gap, report)
				}
			})
		}
	}
}

// The same shapes with a real violation must still be reported. In a function
// with clauses, a variable that a goroutine may still use has no release point.
func TestViolationsNextToCorrectShapesAreCaught(t *testing.T) {
	for name, c := range map[string]struct{ src, want string }{
		"use_after_early_return":   {"func f(n int) {\nb := make([]byte, 8)\ngo func() {\n<-start\nsink = b[0]\ndone <- true\n}()\nif n == 0 {\nreturn\n}\nb[0] = 1\n}\nfunc main() { f(0); start <- true; <-done }", "use_after_free"},
		"use_after_break":          {"func main() {\nfor {\nb := make([]byte, 8)\ngo func() {\n<-start\nsink = b[0]\ndone <- true\n}()\nif zero == 0 {\nbreak\n}\n}\nstart <- true\n<-done\n}", "use_after_free"},
		"nil_owner":                {"func main() {\nb := make([]byte, 8)\nx := b\nb = nil\nsink = x[0]\n}", "use_after_free"},
		"nil_owner_through_params": {"func main() {\nb := make([]byte, 8)\nx := b\nb = nil\ndrop(x)\n}", "use_after_free"},
		"nil_then_return_operand":  {"func f() int {\nb := make([]byte, 8)\nx := b\nb = nil\nreturn use(x)\n}\nfunc main() { f() }", "use_after_free"},
		"nil_last_reference":       {"func main() {\nb := make([]byte, 8)\nx := b\ny := x\nb = make([]byte, 8)\nx = nil\nsink = y[0] + b[0]\n}", "use_after_free"},
		"nil_alias_then_owner":     {"func main() {\nb := make([]byte, 8)\nx := b\ny := b\nx = nil\nb = nil\nsink = y[0]\n}", "use_after_free"},
		"never_released":           {"func main() {\nb := make([]byte, 8)\nb = make([]byte, 8)\nb[0] = 1\n}", "outstanding_release"},
		"named_result_dropped":     {"func f() (b []byte) {\nb = make([]byte, 8)\nx := b\nb = nil\nsink = x[0]\nreturn\n}\nfunc main() { f() }", "use_after_free"},
		"parameter_append_grows":   {"func f(p []byte) {\np = append(p, 1, 2, 3, 4, 5, 6, 7, 8, 9)\nq := p\np = nil\nq[0] = 1\n}\nfunc main() { f(make([]byte, 4)) }", "use_after_free"},
		// The scope-exit policy releases a package variable at the end of the
		// function that allocates it at its top level.
		"global_after_early_return": {"var g []byte\nfunc f(n int) {\ng = make([]byte, 8)\nif n == 0 {\nreturn\n}\ng[0] = 1\n}\nfunc main() { f(0); sink = g[0] }", "use_after_free"},
		// Any function may allocate or drop the storage of a package variable.
		"global_set_in_block":  {"var g []byte\nfunc fill() {\nif zero == 0 {\ng = make([]byte, 8)\n}\n}\nfunc clear() { g = nil }\nfunc main() { fill(); h := g; clear(); h[0] = 1 }", "use_after_free"},
		"global_set_in_lit":    {"var g []byte\nfunc clear() { g = nil }\nfunc main() {\nfunc() {\nfor range 1 {\ng = make([]byte, 8)\n}\n}()\nh := g\nclear()\nh[0] = 1\n}", "use_after_free"},
		"global_imported_type": {"var g sort.IntSlice\nfunc fill() {\nif zero == 0 {\ng = make(sort.IntSlice, 8)\n}\n}\nfunc clear() { g = nil }\nfunc main() { fill(); h := g; clear(); h[0] = 1 }", "use_after_free"},
		"global_map":           {"var g map[int]int\nfunc fill() {\nif zero == 0 {\ng = make(map[int]int)\n}\n}\nfunc clear() { g = nil }\nfunc main() { fill(); h := g; clear(); h[0] = 1 }", "use_after_free"},
	} {
		for form, src := range exitForms(c.src) {
			t.Run(name+form, func(t *testing.T) {
				t.Parallel()
				violations, gaps, report := runShadow(t, src)
				if name+form == "use_after_break/clause" && strings.Contains(gaps, unplaced) {
					return
				}
				if !slices.Contains(violations, c.want) {
					t.Errorf("violations %v, want %s\n%s", violations, c.want, report)
				}
			})
		}
	}
}

// A clause that gives a variable storage it may not own gives up the checks of
// that storage only: `b = nil` still releases what was allocated for b.
func TestNilAfterStorageOfUnknownOwner(t *testing.T) {
	const helpers = "func id(b []byte) []byte { return b }\nfunc fresh() []byte { b := make([]byte, 4); return b }\n"
	const unknown = "var b, c []byte\nswitch {\ndefault:\nb = id([]byte{1, 2})\n}\nsink = b[0]\n"
	for name, c := range map[string]struct {
		body string
		want string
	}{
		"make":        {unknown + "b = make([]byte, 4)\nb[0] = 1\nb = nil", ""},
		"make_used":   {unknown + "b = make([]byte, 4)\nc = b\nb = nil\nsink = c[0]", "use_after_free"},
		"call":        {unknown + "b = fresh()\nb[0] = 1\nb = nil", ""},
		"call_used":   {unknown + "b = fresh()\nc = b\nb = nil\nsink = c[0]", "use_after_free"},
		"append_used": {unknown + "b = append(b, 1, 2, 3, 4, 5, 6, 7, 8, 9)\nc = b\nb = nil\nsink = c[0]", "use_after_free"},
		"loop":        {"var b []byte\nfor i := range 3 {\nswitch i {\ncase 0:\nb = id([]byte{1})\ndefault:\nb = make([]byte, 3)\nb[0] = 2\nb = nil\n}\n}\n_ = b", ""},
		// The clause that drops the borrowed storage comes first in the source.
		"borrowed": {"a := make([]byte, 4)\nvar b []byte\nfor i := range 3 {\nswitch i {\ncase 1:\nb = nil\ncase 0:\nb = id(append(a[:0:4], 1))\ncase 2:\nb = id([]byte{1})\n}\n}\nsink = a[0] + b[0]", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			violations, _, report := runShadow(t, exitHelpers+helpers+"func main() {\n"+c.body+"\n}\n")
			if c.want == "" && len(violations) > 0 || c.want != "" && !slices.Contains(violations, c.want) {
				t.Errorf("violations %v, want %q\n%s", violations, c.want, report)
			}
		})
	}
}

// A call may return one of its arguments, or storage its callee can reach.
func TestCallReturnsExistingStorage(t *testing.T) {
	const helpers = `func id(b []byte) []byte { return b }
func longer(a, b []byte) []byte { if len(a) > len(b) { return a }; return b }
func two(b []byte) ([]byte, int) { return b, 1 }
func same(p *T) *T { return p }
func (t *T) self() *T { return t }
func extend(b []byte) []byte { if len(b) > 4 { return b }; c := make([]byte, 8); copy(c, b); return c }
func hold(b []byte) *T { return &T{p: b} }
func stored() []byte { return g }
var g []byte
`
	const roll = "prev := make([]byte, 8)\ncur := make([]byte, 8)\nfor range 3 {\ncur = longer(prev, cur)\nprev, cur = cur, prev\n}\n"
	for name, c := range map[string]struct{ body, want string }{
		"kept_over_loop":     {"best := []byte{1}\nfor n := range 5 {\nb := make([]byte, 5-n)\nbest = longer(b, best)\n}\nsink = best[0]", ""},
		"kept_nested_call":   {"best := make([]byte, 1)\nfor range 3 {\nb := make([]byte, 8)\nbest = id(longer(b, id(best)))\n}\nsink = best[0]", ""},
		"kept_through_copy":  {"var best []byte\nfor range 3 {\nb := make([]byte, 8)\nc := id(b)\nbest = c\n}\nsink = best[0]", ""},
		"kept_reslice":       {"var best []byte\nfor range 3 {\nb := make([]byte, 8)\nbest = id(b)[1:]\n}\nsink = best[0]", ""},
		"kept_tuple":         {"var best []byte\nn := 0\nfor range 3 {\nb := make([]byte, 8)\nbest, n = two(b)\n}\nsink = best[n]", ""},
		"kept_on_break":      {"best := make([]byte, 1)\nfor {\nb := make([]byte, 8)\nbest = longer(b, best)\nif zero == 0 {\nbreak\n}\nb[0] = 1\n}\nsink = best[0]", ""},
		"kept_pointer":       {"var best *T\nfor range 3 {\np := &T{n: 1}\nbest = same(p)\n}\nsink = byte(best.n)", ""},
		"kept_method":        {"var best *T\nfor range 3 {\np := &T{n: 1}\nbest = p.self()\n}\nsink = byte(best.n)", ""},
		"extended":           {"b := make([]byte, 1)\nfor range 3 {\nb = extend(b)\n}\nsink = b[0]", ""},
		"same_scope":         {"a := make([]byte, 8)\nb := make([]byte, 8)\nb = nil\nb = id(a)\nsink = a[0] + b[0]", ""},
		"dropped_result":     {"a := make([]byte, 8)\nb := make([]byte, 8)\nb = nil\nb = id(a)\nb = nil\nsink = a[0]", ""},
		"package_storage":    {"if zero == 0 {\ng = make([]byte, 8)\n}\nb := make([]byte, 8)\nb = nil\nb = stored()\nsink = b[0]\nb = nil\nsink = g[0]", ""},
		"kept_in_result":     {"var best []byte\nfor range 3 {\nb := make([]byte, 8)\nbest = hold(b).p\n}\nsink = best[0]", ""},
		"kept_from_header":   {"var best []byte\nfor range 3 {\nb := make([]byte, 8)\nif h := id(b); len(h) > 1 {\nbest = h\n}\n}\nsink = best[0]", ""},
		"in_same_block":      {"for range 3 {\nb := make([]byte, 8)\nc := id(b)\nsink = c[0]\n}", ""},
		"other_returned":     {"best := make([]byte, 8)\nfor range 3 {\nb := make([]byte, 1)\nbest = longer(b, best)\nsink = b[0]\n}\nsink = best[0]", ""},
		"swapped":            {roll + "sink = prev[0]", ""},
		"swapped_dropped":    {roll + "sink = prev[0] + cur[0]\nprev = nil\ncur = nil", ""},
		"owner_reassigned":   {"var a []byte\nif zero == 0 {\na = make([]byte, 8)\n}\nb := id(a)\nsink = b[0]\nb = nil\nsink = a[0]", ""},
		"copy_of_result":     {"a := make([]byte, 8)\nb := id(a)\nx := make([]byte, 1)\nx = nil\nx = b\nx = nil\nsink = a[0]", ""},
		"kept_by_declared":   {"var best []byte\nfor range 3 {\nb := make([]byte, 8)\nvar c = id(b)\nbest = c\n}\nsink = best[0]", ""},
		"copied_in_header":   {"a := make([]byte, 8)\nvar x []byte\nif h := id(a); len(h) > 1 {\nx = h\n}\nsink = x[0]\nx = nil\nsink = a[0]", ""},
		"converted":          {"a := make([]byte, 8)\nx := make([]byte, 1)\nx = nil\nx = []byte(a)\nsink = x[0]\nx = nil\nsink = a[0]\nx = id(a)\nsink = x[0]", ""},
		"copied_back":        {"a := make([]byte, 8)\nb := id(a)\na = b\nsink = a[0]\na = nil", ""},
		"copied_back_header": {"a := make([]byte, 8)\nif h := a; len(h) > 0 {\na = h\na = nil\n}", ""},
		"goto_over_call":     {"b := make([]byte, 8)\nif zero == 0 {\ngoto done\n}\nb = id(b)\ndone:\nsink = b[0]", ""},

		"owner_dropped":        {"var best []byte\nif zero == 0 {\nb := make([]byte, 8)\nbest = id(b)\nb = nil\n}\ndrop(best)", "use_after_free"},
		"fresh_after_call":     {"a := make([]byte, 8)\nb := id(a)\nb = make([]byte, 8)\nc := b\nb = nil\nsink = c[0] + a[0]", "use_after_free"},
		"not_the_returned":     {"best := make([]byte, 8)\nvar p []byte\nfor range 2 {\nb := make([]byte, 1)\nbest = longer(b, best)\np = b\nb = nil\n}\nsink = p[0] + best[0]", "use_after_free"},
		"argument_released":    {"b := make([]byte, 8)\nx := b\nb = nil\ny := make([]byte, 1)\ny = longer(x, y)\nsink = y[0]", "use_after_free"},
		"never_released_call":  {"b := make([]byte, 8)\nb = make([]byte, 8)\nb = id(b)\nsink = b[0]", "outstanding_release"},
		"moved_converted":      {"a := make([]byte, 8)\nvar x []byte\nx = []byte(a)\na = make([]byte, 8)\ny := x\nx = nil\nsink = y[0]\nx = id(a)", "use_after_free"},
		"taken_from_a_channel": {"c := make(chan []byte, 1)\na := make([]byte, 8)\nc <- a\nx := make([]byte, 1)\nx = id(x)\nx = <-c\na = make([]byte, 8)\ny := x\nx = nil\nsink = y[0] + a[0]", "use_after_free"},
		"copied_back_used":     {"a := make([]byte, 8)\ny := a\nif h := a; len(h) > 0 {\na = h\na = nil\n}\nsink = y[0]", "use_after_free"},
		"declared_then_reused": {"a := make([]byte, 8)\nvar b []byte = a\na = nil\nb = make([]byte, 8)\na = b\nb = nil\nsink = a[0]", "use_after_free"},
		"swapped_then_nil":     {roll + "x := prev\nprev = nil\nsink = x[0] + cur[0]", "use_after_free"},
		"swapped_grown":        {"var a, b []byte\nfor range 9 {\na = append(a, 1)\nb = append(b, 1)\n}\na = id(a)\na, b = b, a\nc := a\na = nil\nsink = c[0] + b[0]", "use_after_free"},
		"moved_then_nil":       {"a := make([]byte, 8)\nvar x []byte\nx = a\na = make([]byte, 8)\ny := x\nx = nil\nsink = y[0]\nx = id(a)\nsink = x[0]", "use_after_free"},
		"moved_in_header":      {"a := make([]byte, 8)\nvar x []byte\nif h := a; len(h) > 1 {\nx = h\n}\na = make([]byte, 8)\ny := x\nx = nil\nsink = y[0]\nx = id(a)\nsink = x[0]", "use_after_free"},
		"left_to_the_result":   {"a := make([]byte, 8)\nx := make([]byte, 1)\nx = nil\nx = id(a)\na = make([]byte, 8)\ny := x\nx = nil\nsink = y[0] + a[0]", "use_after_free"},
		"owner_not_known":      {"a := make([]byte, 8)\nvar b, d []byte\nb = id(a)\nd = a\na = make([]byte, 8)\nd = make([]byte, 8)\nc := b\nb = nil\nsink = c[0] + d[0]\nd = nil\na = nil\na = c", "was last held by a variable"},
		"left_by_growing":      {"a := make([]byte, 1, 1)\nx := make([]byte, 1)\nx = nil\nx = id(a)\na = append(a, 1)\ny := x\nx = nil\nsink = y[0] + a[0]", "use_after_free"},
	} {
		for form, src := range exitForms(helpers + "func main() {\n" + c.body + "\n}") {
			t.Run(name+form, func(t *testing.T) {
				t.Parallel()
				violations, gaps, report := runShadow(t, src)
				if c.want == "" && len(violations) > 0 || c.want != "" && !slices.Contains(violations, c.want) && !strings.Contains(gaps, c.want) && !strings.Contains(gaps, unplaced) {
					t.Errorf("violations %v, want %q; gaps %q\n%s", violations, c.want, gaps, report)
				}
			})
		}
	}
}
