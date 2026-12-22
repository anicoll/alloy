package ownership

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/tools/go/ssa"

	"github.com/anicoll/alloy/internal/allocid"
	"github.com/anicoll/alloy/internal/analysis"
	"github.com/anicoll/alloy/internal/flow"
	"github.com/anicoll/alloy/internal/load"
)

func loadFiles(t *testing.T, files map[string]string, patterns ...string) *Set {
	t.Helper()
	dir := t.TempDir()
	files["go.mod"] = "module example.com/m\n\ngo 1.24\n"
	for name, src := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if len(patterns) == 0 {
		patterns = []string{"."}
	}
	prog, err := load.Load(load.Options{Dir: dir, Patterns: patterns})
	if err != nil {
		t.Fatal(err)
	}
	return New(analysis.Build(prog))
}

// guards keep the imports of helpers and container used.
var guards = map[string]string{
	"bytes": "var _ = bytes.Equal\n", "encoding/json": "var _ = json.Unmarshal\n", "io": "var _ io.Writer\n",
	"fmt": "var _ = fmt.Sprint\n", "unsafe": "var _ unsafe.Pointer\n",
}

// loadSrc analyses one file. Imports that only a guard uses are left out: the
// loader type-checks every package a program imports from source, which is most
// of what these tests cost.
func loadSrc(t *testing.T, src string) *Set {
	t.Helper()
	for path, guard := range guards {
		rest := strings.Replace(src, guard, "", 1)
		if rest != src && !strings.Contains(rest, filepath.Base(path)+".") {
			src = strings.Replace(rest, "\t\""+path+"\"\n", "", 1)
		}
	}
	src = strings.Replace(src, "import (\n)\n", "", 1)
	return loadFiles(t, map[string]string{"main.go": "package main\n\n" + src})
}

// site returns the only make in fn.
func site(t *testing.T, s *Set, fn string) *flow.AllocSite {
	t.Helper()
	var found *flow.AllocSite
	for _, x := range s.ctx.AllocSites() {
		if x.Function.Name() == fn && x.Kind == "make_slice" {
			if found != nil {
				t.Fatalf("%s has two makes", fn)
			}
			found = x
		}
	}
	if found == nil {
		t.Fatalf("%s has no make", fn)
	}
	return found
}

// storeOf returns the only store of the allocation x.
func storeOf(t *testing.T, x *flow.AllocSite) ssa.Instruction {
	t.Helper()
	var found ssa.Instruction
	for _, u := range *x.Value.Referrers() {
		if st, ok := u.(*ssa.Store); ok && found == nil {
			found = st
		} else if ok {
			t.Fatal("two stores")
		}
	}
	if found == nil {
		t.Fatal("no store")
	}
	return found
}

func names(bs []Blocker) string {
	var out []string
	for _, b := range bs {
		if !slices.Contains(out, b.Name) {
			out = append(out, b.Name)
		}
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

// settled is what a strategy passes that finds nothing against the operation.
func settled(strategy string) []Obligation {
	var out []Obligation
	for _, name := range Owed(strategy) {
		out = append(out, Obligation{Name: name, Proof: "test"})
	}
	return out
}

const helpers = `
import (
	"bytes"
	"encoding/json"
	"io"
)

var _ = bytes.Equal
var _ = json.Unmarshal
var _ io.Writer
var sink []byte
var str string
func use(b []byte) int { return len(b) + int(b[0]) }
func keep(b []byte) { sink = b }
func n() int { return 3 }
`

// Each proof discharges its fact where the design says so, and the same shape
// with the condition broken stays blocked by the named fact.
func TestDecide(t *testing.T) {
	for _, tc := range []struct {
		name     string
		body     string
		strategy string
		accept   []string
		open     string // the open blockers; "" when authorised
		proof    string // a proof some obligation must name
	}{
		{name: "nothing found", body: `b := make([]byte, n()); use(b)`, strategy: Bytes},
		{name: "retained by a callee", body: `b := make([]byte, n()); keep(b)`, strategy: Bytes, open: "callee_retains store_escape"},
		{name: "copied to a string", body: `b := make([]byte, n()); str = string(b)`, strategy: Bytes, proof: "string_conversion_copies"},
		{name: "copied and also retained", body: `b := make([]byte, n()); str = string(b); sink = b`, strategy: Bytes, open: "store_escape"},
		{name: "append source", body: `b := make([]byte, n()); sink = append(sink, b...)`, strategy: Bytes, proof: "append_source_copied"},
		{name: "appended to itself", body: `b := make([]byte, n()); sink = append(b, b[:1]...)`, strategy: Bytes, open: "append_may_replace store_escape"},
		{name: "audited callee", body: `b := make([]byte, n()); _ = bytes.Equal(b, sink)`, strategy: Bytes, proof: "audited_summary"},
		{name: "audited callee, other strategy", body: `b := make([]byte, n()); _ = bytes.Equal(b, sink)`, strategy: Typed, open: "unmodelled_callee"},
		{name: "unaudited callee", body: `b := make([]byte, n()); _ = bytes.Clone(b)`, strategy: Bytes, open: "unmodelled_callee"},
		{name: "io contract not accepted", body: `b := make([]byte, n()); var w io.Writer; w.Write(b)`, strategy: Bytes, open: "dynamic_call"},
		{name: "io contract accepted", body: `b := make([]byte, n()); var w io.Writer; w.Write(b)`, strategy: Bytes, accept: []string{IONoRetain}, proof: IONoRetain},
		{name: "returned", body: `b := make([]byte, n()); return b`, strategy: Bytes, open: "returned returned_to_unknown_caller"},
		{name: "captured", body: `b := make([]byte, n()); f := func() int { return use(b) }; f()`, strategy: Bytes, open: "captured closure_capture_escape"},
		{name: "spawned", body: `b := make([]byte, n()); go use(b)`, strategy: Bytes, open: "spawned"},
		{name: "a store is only the slots' operation", body: `b := make([]byte, n()); sink = b`, strategy: Slots, open: "holder_not_traced store_escape"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ret := "\treturn nil\n"
			if strings.Contains(tc.body, "return b") && !strings.Contains(tc.body, "func()") {
				ret = ""
			}
			s := loadSrc(t, helpers+"func f() []byte {\n\t"+tc.body+"\n"+ret+"}\nfunc main() {}\n")
			s.Accept = tc.accept
			x := site(t, s, "f")
			d := s.Decide(s.Allocation(x), Operation{Strategy: tc.strategy, At: x.Instr}, settled(tc.strategy)...)
			if got := names(d.Open()); got != tc.open || d.Authorised() != (tc.open == "") {
				t.Errorf("open %q, want %q (authorised %v)", got, tc.open, d.Authorised())
			}
			if tc.proof != "" && !slices.ContainsFunc(d.obligations, func(o Obligation) bool { return o.Proof == tc.proof && o.Status != Open }) {
				t.Errorf("no obligation names proof %s: %+v", tc.proof, d.obligations)
			}
			if len(tc.accept) > 0 && !slices.Equal(d.Record("").Assumptions, tc.accept) {
				t.Errorf("assumptions %v", d.Record("").Assumptions)
			}
		})
	}
}

func TestDecideDecoder(t *testing.T) {
	const body = `
type rec struct{ N int }
func f(data []byte) { p := new(rec); json.Unmarshal(data, p) }
func main() {}
`
	s := loadSrc(t, helpers+body)
	i := slices.IndexFunc(s.ctx.AllocSites(), func(x *flow.AllocSite) bool { return x.Function.Name() == "f" })
	x := s.ctx.AllocSites()[i]
	op := Operation{Strategy: Typed, At: x.Instr}
	if d := s.Decide(s.Allocation(x), op, settled(op.Strategy)...); d.Authorised() {
		t.Error("the decoder contract is not accepted by default")
	}
	s.Accept = []string{DecoderNoRetain}
	if d := s.Decide(s.Allocation(x), op, settled(op.Strategy)...); !d.Authorised() || d.Record("").Assumptions[0] != DecoderNoRetain {
		t.Errorf("the accepted contract must authorise as an assumption: %v", d.Open())
	}
	op.Strategy = Bytes
	if d := s.Decide(s.Allocation(x), op, settled(op.Strategy)...); d.Authorised() {
		t.Error("the decoder contract is a proof for typed reuse only")
	}
}

func TestUnknownFactBlocksEveryStrategy(t *testing.T) {
	s := loadSrc(t, helpers+"var slots [4][]byte\nfunc f() { b := make([]byte, n()); use(b) }\nfunc g() { b := make([]byte, n()); slots[0] = b }\nfunc main() {}\n")
	for _, strategy := range []string{Bytes, Growth, Slots, Typed, Regions} {
		x := site(t, s, "f")
		f, at := *s.Allocation(x), x.Instr
		if strategy == Slots {
			x = site(t, s, "g")
			at = storeOf(t, x)
			f = *s.Allocation(x).With(s.Holder(at))
		}
		if d := s.Decide(&f, Operation{Strategy: strategy, At: at}, settled(strategy)...); !d.Authorised() {
			t.Errorf("%s: %v", strategy, d.Open())
		}
		f.facts = append(slices.Clone(f.facts), Fact{Code: "code_of_next_year", Source: SourceTrace, Instr: x.Instr})
		d := s.Decide(&f, Operation{Strategy: strategy, At: at}, settled(strategy)...)
		if d.Authorised() || names(d.Open()) != "code_of_next_year" {
			t.Errorf("%s: a code without a proof must block: %v", strategy, d.Open())
		}
	}
	var zero Decision
	if zero.Authorised() {
		t.Error("a decision that Decide did not make must not authorise")
	}
}

// A reference that leaves the type system is lost where it is converted, in the
// function itself and in a callee, whatever becomes of it, for every strategy.
func TestLostReferencesDecline(t *testing.T) {
	const src = helpers + `
var _ unsafe.Pointer
type rec struct { self *rec; n int }
func byteAt(b []byte) byte { u := uintptr(unsafe.Pointer(&b[0])); u++; return *(*byte)(unsafe.Pointer(u)) }
func addr(p unsafe.Pointer) uintptr { return uintptr(p) }
func number(b []byte) bool { return addr(unsafe.Pointer(&b[0])) == 0 }
func read(r *rec) int { r.self = r; return int(*(*uintptr)(unsafe.Pointer(&r.self))) }
func word(b []byte) uint32 { return *(*uint32)(unsafe.Pointer(&b[0])) }
func text(b []byte) int { return len(unsafe.String(unsafe.SliceData(b), 1)) }
func view(b []byte) int { return len(unsafe.Slice(&b[0], 1)) }
func same(b []byte, p *byte) bool { return &b[0] == p }
func f1() { b := make([]byte, n()); byteAt(b) }
func f2() { b := make([]byte, n()); number(b) }
func f3() { r := new(rec); read(r) }
func f4() { b := make([]byte, n()); word(b) }
func f5() { b := make([]byte, n()); text(b) }
func f6() { b := make([]byte, n()); view(b) }
func f7() { b := make([]byte, n()); same(b, nil) }
func main() { f1(); f2(); f3(); f4(); f5(); f6(); f7() }
`
	s := loadSrc(t, strings.Replace(src, "import (", "import (\n\t\"unsafe\"", 1))
	for fn, want := range map[string]string{
		"f1": "callee_unknown reference_to_integer unsafe_conversion",
		"f2": "callee_unknown reference_to_integer unsafe_conversion",
		"f3": "callee_unknown unsafe_conversion",
		"f4": "callee_unknown unsafe_conversion",
		"f5": "callee_unknown unmodelled_builtin",
		"f6": "callee_unknown unmodelled_builtin",
		"f7": "", // a comparison keeps nothing
	} {
		sites := s.ctx.AllocSites()
		x := sites[slices.IndexFunc(sites, func(x *flow.AllocSite) bool { return x.Function.Name() == fn })]
		for _, strategy := range []string{Bytes, Growth, Typed, Regions} {
			d := s.Decide(s.Allocation(x), Operation{Strategy: strategy, At: x.Instr}, settled(strategy)...)
			got := strings.TrimSuffix(names(d.Open()), " stored_in_followed_memory")
			got = strings.Replace(got, "stored_in_followed_memory ", "", 1)
			if got != want {
				t.Errorf("%s of %s: open %q, want %q", strategy, fn, got, want)
			}
		}
	}
}

// A proof is about one instruction: the same fact elsewhere stays open.
// A store through a pointer that may name a local variable is not harmless when
// the pointer may name something else. For storage without references the answer
// has two sources: the trace, and the rule that only a store that names a
// followed variable directly is accepted.
func TestStoreThroughAPointerToOneOfSeveral(t *testing.T) {
	const src = helpers + `
type point struct{ x, y int }
var best *point
var on bool
var at **point
func cond(b []byte) { cur := b; dst := &cur; if on { dst = &sink }; *dst = cur }
func loop(b []byte) { cur := b; dst := &cur; for range 2 { *dst = cur; dst = &sink } }
func out(o *[]byte, b []byte) { cur := b; dst := &cur; if o != nil { dst = o }; *dst = cur }
func offer(p *point) { cur := p; dst := &cur; if on { dst = &best }; *dst = cur }
func locals(b []byte) { x, y := b, b; dst := &x; if on { dst = &y }; *dst = b; _, _ = x, y }
func direct(b []byte) { cur := b; dst := &cur; *dst = b[1:] }
func number(b []byte) { l := len(b); dst := &l; if on { dst = &best.x }; *dst = cap(b) }
func f1() { b := make([]byte, n()); cond(b) }
func f2() { b := make([]byte, n()); loop(b) }
func f3() { b := make([]byte, n()); out(nil, b) }
func f4() { p := &point{1, 2}; offer(p) }
func f5() { b := make([]byte, n()); locals(b) }
func f6() { b := make([]byte, n()); direct(b) }
func f7() { b := make([]byte, n()); number(b) }
func f8() { var b []byte; b = append(b, 1); cond(b) }
func main() { f1(); f2(); f3(); f4(); f5(); f6(); f7(); f8() }
`
	s := loadSrc(t, src)
	of := func(fn string) (*Facts, ssa.Instruction) {
		if fn == "f4" {
			x := record(t, s, fn, "point")
			return s.Allocation(x), x.Instr
		}
		if fn == "f8" {
			implicit, _ := s.g.ImplicitSites()
			for _, x := range implicit {
				if x.Class == flow.ImplicitAppendGrowth && x.Function.Name() == fn {
					return s.Growth(x), x.Instr
				}
			}
			t.Fatal("no append")
		}
		x := site(t, s, fn)
		return s.Allocation(x), x.Instr
	}
	for _, tc := range []struct{ fn, strategy, open string }{
		{"f1", Bytes, "callee_unknown store_escape"},
		{"f1", Regions, "callee_unknown store_escape"},
		{"f2", Bytes, "callee_unknown store_escape"},
		// The only caller passes nil, which the trace knows and the summary does not.
		{"f3", Bytes, "callee_unknown " + StoredInside},
		{"f4", Typed, "callee_unknown store_escape"},
		{"f8", Growth, "callee_unknown store_escape"},
		// Both variables are followed. The stricter rule declines all the same.
		{"f5", Bytes, StoredInside},
		{"f6", Bytes, ""},
		{"f7", Bytes, ""},
	} {
		facts, ins := of(tc.fn)
		d := s.Decide(facts, Operation{Strategy: tc.strategy, At: ins}, settled(tc.strategy)...)
		if got := names(d.Open()); got != tc.open {
			t.Errorf("%s, %s: open %q, want %q", tc.fn, tc.strategy, got, tc.open)
		}
	}
}

func TestProofAtAnotherInstructionDoesNotDischarge(t *testing.T) {
	s := loadSrc(t, helpers+`
type cache struct{ slots [4][]byte }
func f(c, d *cache) {
	b := make([]byte, n())
	c.slots[0] = b
	d.slots[1] = b
}
func g(c *cache) {
	b := make([]byte, n())
	c.slots[0] = b
}
func h() {
	var a, b []byte
	for i := 0; i < 3; i++ {
		a = append(a, 1)
		b = append(b, 2)
	}
	use(a)
	use(b)
}
func main() { var c, d cache; f(&c, &d); g(&c); h() }
`)
	stores := func(x *flow.AllocSite) []ssa.Instruction {
		var out []ssa.Instruction
		for _, u := range *x.Value.Referrers() {
			if st, ok := u.(*ssa.Store); ok {
				out = append(out, st)
			}
		}
		return out
	}
	g := site(t, s, "g")
	at := stores(g)[0]
	if d := s.Decide(s.Allocation(g).With(s.Holder(at)), Operation{Strategy: Slots, At: at}, settled(Slots)...); !d.Authorised() {
		t.Errorf("the slot store itself is the operation: %v", d.Open())
	}
	if d := s.Decide(s.Allocation(g), Operation{Strategy: Slots, At: at}, settled(Slots)...); d.Authorised() {
		t.Error("the container was not traced")
	}
	f := site(t, s, "f")
	for _, at := range stores(f) {
		d := s.Decide(s.Allocation(f).With(s.Holder(at)), Operation{Strategy: Slots, At: at}, settled(Slots)...)
		if d.Authorised() || names(d.Open()) != "store_escape" {
			t.Errorf("a second store of the value must stay open: %v", d.Open())
		}
	}
	// Growth: appends of another variable are not this buffer's operation.
	implicit, _ := s.g.ImplicitSites()
	var ours []*flow.ImplicitSite
	for _, x := range implicit {
		if x.Class == flow.ImplicitAppendGrowth && x.Function.Name() == "h" {
			ours = append(ours, x)
		}
	}
	if len(ours) != 2 {
		t.Fatalf("%d appends", len(ours))
	}
	if d := s.Decide(s.Growth(ours[0]), Operation{Strategy: Growth, At: ours[0].Instr}, settled(Growth)...); !d.Authorised() {
		t.Errorf("a self append is the operation: %v", d.Open())
	}
	if d := s.Decide(s.Growth(ours[0]), Operation{Strategy: Growth, At: ours[1].Instr}, settled(Growth)...); d.Authorised() {
		t.Error("another append was accepted as the operation")
	}
}

func TestRecursionDeclines(t *testing.T) {
	s := loadSrc(t, helpers+`
func even(b []byte, i int) { if i > 0 { odd(b, i-1) } }
func odd(b []byte, i int) { if i > 0 { even(b, i-1) } }
func f() { b := make([]byte, n()); even(b, 4) }
func main() { f() }
`)
	x := site(t, s, "f")
	if d := s.Decide(s.Allocation(x), Operation{Strategy: Bytes, At: x.Instr}, settled(Bytes)...); names(d.Open()) != CalleeUnknown {
		t.Errorf("want %s, got %v", CalleeUnknown, d.Open())
	}
}

// Both limits are named facts, and no proof exists for either.
func TestForcedLimitsDecline(t *testing.T) {
	var b strings.Builder
	b.WriteString(helpers + "func f() {\n\tb := make([]byte, n())\n")
	for range 10001 { // two references each; the trace follows 20000
		b.WriteString("\tb[1:][0] = 1\n")
	}
	b.WriteString("\tuse(b)\n}\n")
	// Each round summarises one more level, and 12 rounds are not enough.
	b.WriteString("func g() { b := make([]byte, n()); d0(b) }\n")
	for i := range 40 {
		fmt.Fprintf(&b, "func d%d(b []byte) { d%d(b) }\n", i, i+1)
	}
	b.WriteString("func d40(b []byte) { use(b) }\nfunc main() { f(); g() }\n")
	s := loadSrc(t, b.String())
	for fn, want := range map[string]string{"f": analysisLimitReached, "g": SummaryNotConverged} {
		x := site(t, s, fn)
		d := s.Decide(s.Allocation(x), Operation{Strategy: Bytes, At: x.Instr}, settled(Bytes)...)
		if d.Authorised() || names(d.Open()) != want {
			t.Errorf("%s: want %s, got %v", fn, want, d.Open())
		}
	}
}

func TestIdentity(t *testing.T) {
	s := loadSrc(t, helpers+`
func f() { b := make([]byte, n()); use(b) }
func gen[T any](v T) { b := make([]byte, n()); use(b); func() { c := make([]byte, n()); use(c) }() }
func main() { f(); gen(1); gen("x") }
`)
	x := site(t, s, "f")
	op := Operation{Strategy: Bytes, At: x.Instr}
	gens := 0
	for _, y := range s.ctx.AllocSites() {
		if strings.HasPrefix(y.Function.Name(), "gen") && y.Kind == "make_slice" {
			gens++
			if code := s.identity(y.Key); code != "" {
				t.Errorf("%s: instantiations of one source allocation are not ambiguous: %s", y.ID, code)
			}
		}
	}
	if gens != 4 {
		t.Fatalf("%d generic allocations", gens)
	}
	for _, bad := range []allocid.ID{{}, {File: x.Key.File, Line: x.Key.Line, Function: "f", Ordinal: 1}, {File: "other.go", Line: 1, Column: 1, Function: "f", Ordinal: 1}} {
		f := *s.Allocation(x)
		f.id = bad
		if d := s.Decide(&f, op, settled(op.Strategy)...); names(d.Open()) != NoDecision {
			t.Errorf("%+v: want %s, got %v", bad, NoDecision, d.Open())
		}
	}
	// A different allocation at the position the rewriter joins on.
	other := x.Key
	other.Ordinal++
	s.byPos[posKey(x.Key)] = append(s.byPos[posKey(x.Key)], allocated{other, x.Function})
	if d := s.Decide(s.Allocation(x), op, settled(op.Strategy)...); names(d.Open()) != AmbiguousIdentity {
		t.Errorf("want %s, got %v", AmbiguousIdentity, d.Open())
	}
}

func TestTypeKeyIgnoresSpelling(t *testing.T) {
	s := loadSrc(t, `
type named struct{ n int }
type A = named
type B = func(A) []A
var x struct { s [2][]A; f func(A, ...int) B; m map[string]*A; c <-chan A; i interface{ M(A) }; e any }
var y struct { s [2][]named; f func(named, ...int) func(named) []named; m map[string]*named; c <-chan named; i interface{ M(named) }; e interface{} }
var z struct { s [2][]named; f func(named, []int) func(named) []named; m map[string]*named; c <-chan named; i interface{ M(named) }; e interface{} }
func main() {}
`)
	key := func(name string) string { return TypeKey(pointee(s.g.Prog.Roots[0].Var(name).Type())) }
	if key("x") != key("y") {
		t.Errorf("identical types:\n%s\n%s", key("x"), key("y"))
	}
	if key("y") == key("z") {
		t.Error("different types share a key")
	}
}

const container = `
import (
	"fmt"
	"unsafe"
)
var _ = fmt.Sprint
var _ unsafe.Pointer
type cache struct { slots [4][]byte; n int }
func (c *cache) put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}
func sum(b []byte) int { return len(b) + int(b[0]) }
func (c *cache) sum(i int) int { return sum(c.slots[i]) }
`

func holderFacts(t *testing.T, s *Set, fn string) string {
	t.Helper()
	for f := range s.theWorld().analysed {
		if f.Name() != fn {
			continue
		}
		for _, b := range f.Blocks {
			for _, ins := range b.Instrs {
				if st, ok := ins.(*ssa.Store); ok {
					if _, ok := st.Addr.(*ssa.IndexAddr); ok {
						var bs []Blocker
						for _, x := range s.Holder(st).facts {
							bs = append(bs, Blocker{Name: x.Code})
						}
						return names(bs)
					}
				}
			}
		}
	}
	t.Fatalf("%s has no slot store", fn)
	return ""
}

// Every way a slot, the container or a copy of it can be reached other than
// through the loads and stores the trace follows is a named fact.
func TestHolder(t *testing.T) {
	for _, tc := range []struct{ name, src, want string }{
		{"read only", `func main() { c := &cache{}; c.put(0, []byte("a")); c.sum(0) }`, ""},
		{"struct variable", `func main() { var c cache; c.put(0, []byte("a")); c.sum(0) }`, ""},
		{"kept alive", `import "runtime"
			func main() { var c cache; c.put(0, []byte("a")); c.sum(0); runtime.KeepAlive(&c) }`, ""},
		{"copied out", `func (c *cache) out(d []byte) []byte { return append(d, c.slots[0]...) }
			func (c *cache) str() string { return string(c.slots[0]) }
			func main() { c := &cache{}; c.put(0, []byte("a")); c.sum(0); c.out(nil); fmt.Println(c.str()) }`, ""},
		{"index range", `func main() { c := &cache{}; c.put(0, []byte("a")); for i := range c.slots { c.sum(i) } }`, ""},
		{"empty values move", `type outer struct { a int; c cache }
			func mk(n int) cache { return cache{n: n} }
			func mk2() (cache, error) { var c cache; c.n = 2; return c, nil }
			func main() {
				c := mk(1); c.put(0, []byte("a")); c.sum(0)
				o := outer{a: 1, c: cache{n: 3}}; o.c.put(0, nil)
				d, _ := mk2(); d.put(0, nil)
				c = cache{}; m := map[int]*cache{1: {}}; m[1].put(0, nil)
			}`, ""},

		{"slot address stored", `var p *[]byte
			func main() { c := &cache{}; c.put(0, []byte("a")); c.sum(0); p = &c.slots[0] }`, "holder_published store_escape"},
		{"slot address passed", `func rd(p *[]byte) int { return len(*p) }
			func main() { c := &cache{}; c.put(0, []byte("a")); c.sum(0); rd(&c.slots[0]) }`, "holder_published"},
		{"slot address merged", `func main() { c := &cache{}; c.put(0, []byte("a")); c.sum(0); p := &c.slots[0]; if c.n > 0 { p = &c.slots[1] }; *p = nil }`, "holder_published"},
		{"container address passed", `func rd(p *[4][]byte) int { return len(p[0]) }
			func main() { c := &cache{}; c.put(0, []byte("a")); c.sum(0); rd(&c.slots) }`, "holder_published"},
		{"container sliced", `func main() { c := &cache{}; c.put(0, []byte("a")); c.sum(0); s := c.slots[:]; _ = len(s[0]) }`, "holder_published"},

		{"assigned", `func main() { c := &cache{}; c.put(0, []byte("a")); c.sum(0); d := *c; d.sum(0) }`, "holder_copied"},
		{"argument", `func f(c cache) int { return c.n }
			func main() { c := &cache{}; c.put(0, []byte("a")); c.sum(0); f(*c) }`, "holder_copied"},
		{"value receiver", `func (c cache) val() int { return sum(c.slots[0]) }
			func main() { c := &cache{}; c.put(0, []byte("a")); c.sum(0); c.val() }`, "holder_copied"},
		{"returned by value", `func (c *cache) all() [4][]byte { return c.slots }
			func main() { c := &cache{}; c.put(0, []byte("a")); c.sum(0); c.all() }`, "holder_copied returned"},
		{"filled, then returned", `func mk() cache { var c cache; c.put(0, []byte("a")); return c }
			func main() { a := mk(); a.put(0, nil); a.sum(0) }`, "holder_copied"},
		{"copied from a field of another type", `type T struct { a [4][]byte }
			func mk(b []byte) T { var t T; t.a[0] = b; return t }
			func main() { c := &cache{}; c.slots = mk([]byte("a")).a; c.put(0, nil); c.sum(0) }`, "holder_copied"},
		{"copied from a nested field", `type T struct { u struct { n int; a [4][]byte } }
			func mk(b []byte) (t T, err error) { p := &t.u; p.a[0] = b; return t, nil }
			func main() { t, _ := mk([]byte("a")); c := &cache{slots: t.u.a}; c.put(0, nil); c.sum(0) }`, "holder_copied"},
		{"copied from an array of arrays", `func mk(b []byte) (a [2][4][]byte) { a[1][0] = b; return a }
			func main() { x := mk([]byte("a")); c := &cache{slots: x[1]}; c.put(0, nil); c.sum(0) }`, "holder_copied"},
		{"an empty field of another type", `type T struct { a [4][]byte; name []byte; n [3]int }
			func mk(b []byte) T { t := T{name: b}; t.n[1] = 2; return t }
			func main() { c := &cache{}; c.slots = mk([]byte("a")).a; c.put(0, nil); c.sum(0) }`, ""},
		{"generic method through an interface", `var c cache
			type t[T any] struct{}
			func (t[T]) get() []byte { return c.slots[0] }
			func main() { c.put(0, []byte("a")); c.sum(0); var g interface{ get() []byte } = t[int]{}; g.get() }`, "accessor_not_analysed"},
		{"appended", `func main() { xs := make([]cache, 1); xs[0].put(0, []byte("a")); xs[0].sum(0); ys := append([]cache(nil), xs...); ys[0].sum(0) }`, "holder_copied"},
		{"copy builtin", `func main() { xs := make([]cache, 1); xs[0].put(0, []byte("a")); xs[0].sum(0); ys := make([]cache, 1); copy(ys, xs) }`, "holder_copied"},
		{"composite literal", `func main() { c := &cache{}; c.put(0, []byte("a")); c.sum(0); d := cache{slots: c.slots}; d.sum(0) }`, "holder_copied"},
		{"range value", `func main() { xs := []cache{{}}; xs[0].put(0, []byte("a")); xs[0].sum(0); for _, x := range xs { x.sum(0) } }`, "holder_copied"},
		{"range slots by value", `func main() { c := &cache{}; c.put(0, []byte("a")); c.sum(0); for _, b := range c.slots { sum(b) } }`, "holder_copied"},
		{"boxed", `func main() { c := &cache{}; c.put(0, []byte("a")); c.sum(0); var x any = *c; _ = x }`, "holder_copied holder_reaches_reflect_or_unsafe"},
		{"boxed pointer", `func main() { c := &cache{}; c.put(0, []byte("a")); c.sum(0); fmt.Println(c) }`, "holder_reaches_reflect_or_unsafe"},
		{"channel", `func main() { ch := make(chan cache, 1); c := &cache{}; c.put(0, []byte("a")); c.sum(0); ch <- *c; d := <-ch; d.sum(0) }`, "holder_copied"},
		{"map value", `func main() { m := map[int]cache{}; c := &cache{}; c.put(0, []byte("a")); c.sum(0); m[0] = *c; d, _ := m[0]; d.sum(0) }`, "holder_copied"},
		{"outer struct copied", `type outer struct { c cache }
			func main() { var o outer; o.c.put(0, []byte("a")); o.c.sum(0); p := o; p.c.sum(0) }`, "holder_copied"},
		{"array of outer", `type outer struct { c [2]cache }
			func main() { var o outer; o.c[0].put(0, []byte("a")); o.c[0].sum(0); p := o.c; p[1].sum(0) }`, "holder_copied"},

		{"filled array assigned", `func main() { c := &cache{}; c.put(0, []byte("a")); c.sum(0); x := [4][]byte{[]byte("b")}; c.slots = x }`, "holder_copied"},
		{"filled array returned", `func mk(b []byte) [4][]byte { return [4][]byte{0: b} }
			func main() { c := &cache{}; c.put(0, []byte("a")); c.sum(0); c.slots = mk(nil) }`, "holder_copied"},
		{"filled literal", `func main() { c := &cache{}; c.put(0, []byte("a")); c.sum(0); x := [4][]byte{[]byte("b")}; d := cache{slots: x}; d.sum(0); *c = d }`, "holder_copied"},
		{"emptied", `func main() { c := &cache{}; c.put(0, []byte("a")); c.sum(0); c.slots = [4][]byte{}; x := [4][]byte{nil}; c.slots = x; *c = cache{} }`, ""},

		{"pointer converted", `type view cache
			func main() { c := &cache{}; c.put(0, []byte("a")); c.sum(0); _ = (*view)(c).n }`, "holder_type_converted"},
		{"converted from the other type", `type view cache
			func main() { v := &view{}; c := (*cache)(v); c.put(0, []byte("a")); c.sum(0) }`, "holder_type_converted"},
		{"unnamed type", `func main() { c := &cache{}; c.put(0, []byte("a")); c.sum(0); p := (*struct { slots [4][]byte; n int })(c); _ = p.n }`, "holder_type_converted"},
		{"alias is the same type", `type other = cache
			func rd(o *other) []byte { return o.slots[0] }
			func main() { c := &cache{}; c.put(0, []byte("a")); c.sum(0); rd(c) }`, "returned"},
		{"unsafe", `func main() { c := &cache{}; c.put(0, []byte("a")); c.sum(0); p := unsafe.Pointer(&c.n); _ = p }`, "holder_reaches_reflect_or_unsafe"},
		{"unsafe.Slice from a neighbour", `func main() { c := &cache{}; c.put(0, []byte("a")); c.sum(0); s := unsafe.Slice(&c.n, 9); _ = s[1] }`, "holder_reaches_reflect_or_unsafe"},
		{"unsafe.String", `func main() { c := &cache{}; c.put(0, []byte("a")); c.sum(0); b := []byte("b"); _ = unsafe.String(unsafe.SliceData(b), 1) }`, "holder_reaches_reflect_or_unsafe"},

		{"interface method", `type t struct{}
			var c cache
			func (t) get() []byte { return c.slots[0] }
			func main() { c.put(0, []byte("a")); c.sum(0); var g interface{ get() []byte } = t{}; g.get() }`, "accessor_not_analysed"},
		{"uncalled method that calls an accessor", `var c cache
			type t struct{}
			func (t) run() { go c.sum(0) }
			func main() { c.put(0, []byte("a")); c.sum(0) }`, "accessor_not_analysed"},
		{"another package's generic", `import "sync/atomic"
			var p atomic.Pointer[cache]
			func main() { c := &cache{}; c.put(0, []byte("a")); c.sum(0); p.Store(c) }`, "accessor_not_analysed"},
		{"never instantiated", `func peek[T any](c *cache, _ T) []byte { return c.slots[0] }
			func main() { c := &cache{}; c.put(0, []byte("a")); c.sum(0) }`, "accessor_not_analysed"},
		{"never instantiated, does not touch it", `func other[T any](v T) []T { return []T{v} }
			type box[T any] struct{ slots [4][]T }
			func (b *box[T]) get() []T { return b.slots[0] }
			func main() { c := &cache{}; c.put(0, []byte("a")); c.sum(0) }`, ""},
		{"instantiated by an uncalled method", `func peek[T any](c *cache, _ T) []byte { return c.slots[0] }
			type t struct{ c *cache }
			func (x t) get() []byte { return peek(x.c, 1) }
			func main() { c := &cache{}; c.put(0, []byte("a")); c.sum(0) }`, "accessor_not_analysed"},
		{"generic accessor", `func peek[T any](c *cache, _ T) []byte { return c.slots[0] }
			func main() { c := &cache{}; c.put(0, []byte("a")); c.sum(0); peek(c, 1) }`, "returned"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			src, body := container, tc.src
			if im, rest, ok := strings.Cut(body, "\n"); ok && strings.HasPrefix(im, "import") {
				src, body = im+"\n"+src, rest
			}
			if got := holderFacts(t, loadSrc(t, src+"\n"+body), "put"); got != tc.want {
				t.Errorf("facts %q, want %q", got, tc.want)
			}
		})
	}
}

// A generic container is judged by its instantiations. Every method of one can
// run, as with any other type; an accessor for another instantiation reaches
// other memory.
func TestHolderGeneric(t *testing.T) {
	const src = `
type cache[T any] struct { slots [4][]T }
func (c *cache[T]) put(i int, v []T) { d := make([]T, len(v)); copy(d, v); c.slots[i] = d }
func (c *cache[T]) size(i int) int { return len(c.slots[i]) }
GET { return c.slots[i] }
type t struct{}
var g cache[byte]
func (t) leak() []byte { return LEAK }
func main() { var c cache[byte]; c.put(0, []byte("a")); c.size(0); USE }
`
	const (
		method   = "func (c *cache[T]) get(i int) []T"
		function = "func get[T any](c *cache[T], i int) []T"
		none     = "func (c *cache[T]) nothing(i int) []T { return nil }\nfunc read(c *[4][]string, i int) []string { return c[i] }\nfunc none(c struct{ slots [4][]string }, i int) []string"
	)
	for _, tc := range []struct{ get, leak, use, want string }{
		{method, "nil", "", "accessor_not_analysed"},
		{method, "nil", "c.get(0)", "returned"},
		{method, "nil", "var o cache[int]; o.get(0)", "accessor_not_analysed"},
		{method, "g.get(0)", "", "accessor_not_analysed"},
		{none, "nil", "", ""},
		{none, "nil", "var o cache[int]; o.size(0)", ""},
		{function, "nil", "", "accessor_not_analysed"},
		{function, "nil", "get(&c, 0)", "returned"},
		{function, "nil", "var o cache[int]; get(&o, 0)", ""}, // another instantiation is another type
		{function, "get(&g, 0)", "", "accessor_not_analysed"},
	} {
		if got := holderFacts(t, loadSrc(t, strings.NewReplacer("GET", tc.get, "LEAK", tc.leak, "USE", tc.use).Replace(src)), "put"); got != tc.want {
			t.Errorf("%+v: facts %q, want %q", tc, got, tc.want)
		}
	}
}

// Code that is not loaded counts: a container another package can copy or read
// is closed only when a program that imports it is loaded with everything in
// between.
func TestHolderOpenWorld(t *testing.T) {
	const body = `
func (c *Cache) Put(i int, v []byte) { d := make([]byte, len(v)); copy(d, v); c.slots[i] = d }
func (c *Cache) Sum(i int) int { return len(c.slots[i]) }
func run() { c := &Cache{}; c.Put(0, nil); c.Sum(0) }
func init() { run() }
`
	const user = "package main\n\nimport \"example.com/m/lib\"\n\nfunc main() { lib.Use() }\n"
	for _, tc := range []struct {
		name, lib string
		patterns  []string
		want      string
	}{
		{"exported type", "type Cache struct{ slots [4][]byte }" + body + "func Use() {}", []string{"./lib"}, AccessorNotAnalysed},
		{"a program that imports it", "type Cache struct{ slots [4][]byte }" + body + "func Use() {}", []string{"./..."}, ""},
		{"a user in between is not loaded", "type Cache struct{ slots [4][]byte }" + body + "func Use() {}", []string{".", "./lib"}, AccessorNotAnalysed},
		{"never leaves the package", "type c struct{ slots [4][]byte }" + strings.ReplaceAll(body, "Cache", "c") + "func Use() {}", []string{"./lib"}, ""},
		{"returned by an exported function", "type c struct{ slots [4][]byte }" + strings.ReplaceAll(body, "Cache", "c") + "func Use() *c { return nil }", []string{"./lib"}, AccessorNotAnalysed},
		{"inside an exported struct", "type c struct{ slots [4][]byte }\ntype Box struct { c }" + strings.ReplaceAll(body, "Cache", "c") + "func Use() {}", []string{"./lib"}, AccessorNotAnalysed},
		{"pointer in an unexported field", "type c struct{ slots [4][]byte }\ntype Box struct { p *c }" + strings.ReplaceAll(body, "Cache", "c") + "func Use() {}", []string{"./lib"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			files := map[string]string{"lib/lib.go": "package lib\n\n" + tc.lib + "\n", "main.go": user}
			if strings.HasPrefix(tc.name, "a user in between") {
				files["mid/mid.go"] = "package mid\n\nimport \"example.com/m/lib\"\n\nfunc Use() { lib.Use() }\n"
				files["main.go"] = strings.ReplaceAll(user, "lib", "mid")
			}
			if got := holderFacts(t, loadFiles(t, files, tc.patterns...), "Put"); got != tc.want {
				t.Errorf("facts %q, want %q", got, tc.want)
			}
		})
	}
	t.Run("package variables", func(t *testing.T) {
		for name, want := range map[string]string{"Table": AccessorNotAnalysed, "table": ""} {
			src := "package lib\n\nvar NAME [4][]byte\n\nfunc Put(i int, v []byte) { d := make([]byte, len(v)); copy(d, v); NAME[i] = d }\nfunc Len(i int) int { return len(NAME[i]) }\n"
			if got := holderFacts(t, loadFiles(t, map[string]string{"lib/lib.go": strings.ReplaceAll(src, "NAME", name)}, "./lib"), "Put"); got != want {
				t.Errorf("%s: facts %q, want %q", name, got, want)
			}
		}
	})
}

// No proof discharges a limit, and a trace that stopped early proves nothing by
// what it lacks: here it ends before it comes to the store.
func TestLimitIsNotAboutACopy(t *testing.T) {
	var b strings.Builder
	b.WriteString(helpers + "func f() {\n\tb := make([]byte, n())\n\ts := string(b)\n")
	b.WriteString("\tc1 := b[1:]\n\tc2 := c1[1:]\n\tc3 := c2[1:]\n\tc4 := c3[1:]\n\tsink = c4\n")
	for range 20100 {
		b.WriteString("\tstr = s[1:]\n")
	}
	b.WriteString("}\nfunc main() { f() }\n")
	s := loadSrc(t, b.String())
	x := site(t, s, "f")
	for _, strategy := range []string{Bytes, Growth, Typed, Regions} {
		d := s.Decide(s.Allocation(x), Operation{Strategy: strategy, At: x.Instr}, settled(strategy)...)
		if d.Authorised() || !strings.Contains(names(d.Open()), analysisLimitReached) {
			t.Errorf("%s: authorised %v, open %v", strategy, d.Authorised(), names(d.Open()))
		}
	}
	// Whatever rule a fact claims, and whatever strategy asks.
	for _, code := range []string{analysisLimitReached, SummaryNotConverged, MethodsNotEnumerated} {
		for _, rule := range []string{stringCopies, appendSourceCopied} {
			if p := s.proofFor(&Facts{}, Fact{Code: code, Instr: x.Instr, copyRule: rule}, Operation{Strategy: Bytes, At: x.Instr}); p != nil {
				t.Errorf("%s discharges %s", p.Name, code)
			}
		}
	}
}

// The same for a container: a value that has too many uses to follow.
func TestHolderLimit(t *testing.T) {
	var b strings.Builder
	b.WriteString("func main() { c := &cache{}; c.put(0, []byte(\"a\")); c.sum(0); read(c.slots[1]) }\nfunc read(o []byte) {\n")
	for range 10001 {
		b.WriteString("\to[1:][0] = 1\n")
	}
	b.WriteString("}\n")
	s := loadSrc(t, container+b.String())
	if got := holderFacts(t, s, "put"); got != analysisLimitReached {
		t.Errorf("facts %q, want %q", got, analysisLimitReached)
	}
}

// Decide answers only for the operation that the facts are about.
func TestDecideChecksTheOperation(t *testing.T) {
	s := loadSrc(t, helpers+`
type cache struct{ slots [4][]byte }
type other struct{ slots [4][]byte }
func put(c *cache) { b := make([]byte, n()); c.slots[0] = b }
func putOther(o *other) { b := make([]byte, n()); o.slots[0] = b }
func foreign(c *cache, b []byte) { c.slots[0] = b }
func free() { b := make([]byte, n()); use(b) }
func grow() { for range 3 { var a []byte; for i := range n() { a = append(a, byte(i)) }; use(a) } }
func grow2() { for range 3 { var a []byte; for i := range n() { a = append(a, byte(i)) }; use(a) } }
func main() { var c cache; put(&c); foreign(&c, nil); var o other; putOther(&o); free(); grow(); grow2() }
`)
	var foreign ssa.Instruction
	for f := range s.theWorld().analysed {
		if f.Name() == "foreign" {
			foreign = f.Blocks[0].Instrs[len(f.Blocks[0].Instrs)-2]
		}
	}
	put, putOther, free := site(t, s, "put"), site(t, s, "putOther"), site(t, s, "free")
	at, atOther := storeOf(t, put), storeOf(t, putOther)
	implicit, _ := s.g.ImplicitSites()
	appends := map[string]*flow.ImplicitSite{}
	for _, x := range implicit {
		if x.Class == flow.ImplicitAppendGrowth {
			appends[x.Function.Name()] = x
		}
	}
	grow, grow2 := appends["grow"], appends["grow2"]
	elsewhere := loadSrc(t, helpers+"func free() { b := make([]byte, n()); use(b) }\nfunc main() { free() }\n")
	for _, tc := range []struct {
		name string
		f    *Facts
		op   Operation
		want string
	}{
		{"slots", s.Allocation(put).With(s.Holder(at)), Operation{Strategy: Slots, At: at}, ""},
		{"bytes", s.Allocation(free), Operation{Strategy: Bytes, At: free.Instr}, ""},
		{"growth", s.Growth(grow), Operation{Strategy: Growth, At: grow.Instr, Group: []ssa.Instruction{grow.Instr}}, ""},

		{"unknown strategy", s.Allocation(free), Operation{Strategy: "nonsense", At: free.Instr}, UnknownStrategy},
		{"no strategy", s.Allocation(free), Operation{At: free.Instr}, UnknownStrategy},
		{"no program point", s.Allocation(free), Operation{Strategy: Bytes}, OperationUnknown},
		{"another program point", s.Allocation(free), Operation{Strategy: Bytes, At: free.Instr.Block().Instrs[0]}, OperationMismatch},
		{"another function", s.Allocation(free), Operation{Strategy: Bytes, At: foreign}, OperationMismatch},
		{"another allocation", s.Allocation(free), Operation{Strategy: Typed, At: put.Instr}, OperationMismatch},
		{"slots without a container", s.Allocation(free), Operation{Strategy: Slots, At: at}, HolderNotTraced},
		{"a store of something else", s.Allocation(free).With(s.Holder(foreign)), Operation{Strategy: Slots, At: foreign}, OperationMismatch},
		{"another container", s.Allocation(putOther).With(s.Holder(at)), Operation{Strategy: Slots, At: atOther}, OperationMismatch},
		{"not a store", s.Allocation(put).With(s.Holder(at)), Operation{Strategy: Slots, At: put.Instr}, OperationMismatch},
		{"an append elsewhere", s.Growth(grow), Operation{Strategy: Growth, At: grow.Instr, Group: []ssa.Instruction{grow2.Instr}}, OperationMismatch},
		{"facts about nothing", &Facts{id: free.Key, set: s}, Operation{Strategy: Bytes, At: free.Instr}, OperationMismatch},
		{"another program's facts", elsewhere.Allocation(site(t, elsewhere, "free")), Operation{Strategy: Bytes, At: site(t, elsewhere, "free").Instr}, NoDecision + " " + OperationMismatch},
	} {
		d := s.Decide(tc.f, tc.op, settled(tc.op.Strategy)...)
		if d.Authorised() != (tc.want == "") || !strings.Contains(names(d.Open()), tc.want) {
			t.Errorf("%s: authorised %v, open %q, want %q", tc.name, d.Authorised(), names(d.Open()), tc.want)
		}
	}
}

// Every blocker of a record says where, and in an authorised one belongs to an
// obligation that names the proof which discharged it.
func TestRecordTiesBlockersToProofs(t *testing.T) {
	s := loadSrc(t, helpers+`
func f() { for range 3 { b := make([]byte, n()); str = string(b); json.Marshal(string(b)) } }
func main() { f() }
`)
	x := site(t, s, "f")
	d := s.Decide(s.Allocation(x), Operation{Strategy: Bytes, At: x.Instr}, append(settled(Bytes), Obligation{Name: "own"})...)
	if !d.Authorised() {
		t.Fatalf("open %v", d.Open())
	}
	checkRecord(t, d.Record(""))
	if d.Decline(Obligation{Name: "late", Blockers: []Blocker{{Name: "no_position"}}}); d.Authorised() {
		t.Error("declined afterwards, still authorised")
	}
	checkRecord(t, d.Record(""))
	if fact := s.Allocation(x).facts[0]; fact.Detail == "" || d.blockers[0].Detail != fact.Detail {
		t.Errorf("the detail of %+v is lost: %+v", fact, d.blockers[0])
	}
}

func checkRecord(t *testing.T, r Record) {
	t.Helper()
	if len(r.Blockers) == 0 {
		t.Error("no blocker to check")
	}
	for _, b := range r.Blockers {
		if b.Position == "" || b.Position == "-" {
			t.Errorf("%s has no position", b.Name)
		}
		if r.Decision == "authorise" && !slices.ContainsFunc(r.Obligations, func(o Obligation) bool {
			return o.Status != Open && o.Proof != "" && slices.Contains(o.Evidence, b.Position)
		}) {
			t.Errorf("%s at %s is tied to no proof: %+v", b.Name, b.Position, r.Obligations)
		}
	}
}

// An obligation that the strategy owes and does not pass, or passes without a
// proof, is open and not taken for settled. So is what is derived from it.
func TestObligationNotPassedIsOpen(t *testing.T) {
	s := loadSrc(t, helpers+`
var slots [4][]byte
func f() { b := make([]byte, n()); use(b) }
func g() { b := make([]byte, n()); slots[0] = b }
func h() { var a []byte; for i := range n() { a = append(a, byte(i)) }; use(a) }
func main() { f(); g(); h() }
`)
	free, put := site(t, s, "f"), site(t, s, "g")
	at := storeOf(t, put)
	implicit, _ := s.g.ImplicitSites()
	i := slices.IndexFunc(implicit, func(x *flow.ImplicitSite) bool {
		return x.Class == flow.ImplicitAppendGrowth && x.Function.Name() == "h"
	})
	for strategy, about := range map[string]struct {
		f    *Facts
		at   ssa.Instruction
		owes []string
	}{
		Bytes:   {s.Allocation(free), free.Instr, []string{NotLoopCarried}},
		Typed:   {s.Allocation(free), free.Instr, []string{NotLoopCarried}},
		Regions: {s.Allocation(free), free.Instr, []string{CohortInOneIteration}},
		Growth:  {s.Growth(implicit[i]), implicit[i].Instr, []string{PreviousGenerationDead}},
		Slots:   {s.Allocation(put).With(s.Holder(at)), at, []string{OldValueDead, OwnedStorage, SupportedSlot}},
	} {
		op := Operation{Strategy: strategy, At: about.at}
		if d := s.Decide(about.f, op, settled(strategy)...); !d.Authorised() {
			t.Fatalf("%s: %v", strategy, d.Open())
		}
		if !slices.Equal(Owed(strategy), about.owes) {
			t.Errorf("%s owes %v, want %v", strategy, Owed(strategy), about.owes)
		}
		for _, name := range about.owes {
			own := settled(strategy)
			i := slices.IndexFunc(own, func(o Obligation) bool { return o.Name == name })
			for how, passed := range map[string][]Obligation{
				"missing":       slices.Delete(slices.Clone(own), i, i+1),
				"without proof": append(slices.Delete(slices.Clone(own), i, i+1), Obligation{Name: name}),
			} {
				d := s.Decide(about.f, op, passed...)
				if d.Authorised() || names(d.Open()) != ObligationNotPassed {
					t.Errorf("%s, %s %s: authorised %v, open %q", strategy, name, how, d.Authorised(), names(d.Open()))
				}
				open := 0
				for _, o := range d.Record("").Obligations {
					if o.Name == name || name == loopOrder[strategy] && o.Name == NotLoopCarried {
						if o.Status == Open {
							open++
						}
					}
				}
				if want := 1 + len(loopOrder[strategy][:min(1, len(loopOrder[strategy]))]); open != want {
					t.Errorf("%s, %s %s: %d open obligations, want %d", strategy, name, how, open, want)
				}
			}
		}
	}
}

// The facts about a container join only those that the same analysis found
// about the allocation.
func TestWithRefusesAnotherSet(t *testing.T) {
	const src = "var slots [4][]byte\nfunc g() { b := make([]byte, n()); slots[0] = b }\nfunc main() { g() }\n"
	s, other := loadSrc(t, helpers+src), loadSrc(t, helpers+src)
	x := site(t, s, "g")
	at := storeOf(t, x)
	op := Operation{Strategy: Slots, At: at}
	if d := s.Decide(s.Allocation(x).With(s.Holder(at)), op, settled(Slots)...); !d.Authorised() {
		t.Fatal(d.Open())
	}
	for name, holder := range map[string]*Facts{
		"another program":           other.Holder(storeOf(t, site(t, other, "g"))),
		"another set, same program": New(s.ctx).Holder(at),
		"not a container":           s.Allocation(x),
		"none":                      nil,
		"made elsewhere":            {},
	} {
		d := s.Decide(s.Allocation(x).With(holder), op, settled(Slots)...)
		if d.Authorised() || !strings.Contains(names(d.Open()), HolderElsewhere) {
			t.Errorf("%s: authorised %v, open %q", name, d.Authorised(), names(d.Open()))
		}
	}
	// Nor does Decide take the facts of another set.
	if d := New(s.ctx).Decide(s.Allocation(x).With(s.Holder(at)), op, settled(Slots)...); d.Authorised() || !strings.Contains(names(d.Open()), OperationMismatch) {
		t.Errorf("another set's facts: authorised %v, open %q", d.Authorised(), names(d.Open()))
	}
}

// What a caller gets from Facts is a copy.
func TestFactsCannotBeChanged(t *testing.T) {
	s := loadSrc(t, helpers+"func f() { b := make([]byte, n()); keep(b) }\nfunc main() { f() }\n")
	x := site(t, s, "f")
	op := Operation{Strategy: Bytes, At: x.Instr}
	facts := s.Allocation(x)
	want := names(s.Decide(facts, op, settled(Bytes)...).Open())
	got := facts.List()
	if len(got) == 0 || want == "" {
		t.Fatal("no fact to change")
	}
	for i := range got {
		got[i] = Fact{Code: storeEscape, copyRule: stringCopies}
	}
	_ = append(got[:0], Fact{})
	if open := names(s.Decide(s.Allocation(x), op, settled(Bytes)...).Open()); open != want {
		t.Errorf("open %q after the copy was changed, want %q", open, want)
	}
}
