package reuse

import (
	"fmt"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/appendgen"
	"github.com/anicoll/alloy/internal/load"
)

const growthProgram = `package main

import (
	"fmt"
	"runtime"
	"strings"
)

var sink []byte
var kept [][]byte

func checksum(b []byte) int {
	t := 0
	for i, c := range b {
		t += int(c) * (i%7 + 1)
	}
	return t + len(b)
}

func remember(b []byte) { sink = b }

func capOf(b []byte) int { return cap(b) }

// eligible: a line is built per iteration and consumed by a reader of the
// buffer. The loop body has an early continue and a nested loop.
func lines(items [][]string) []int {
	var out []int
	for _, it := range items {
		var buf []byte
		if len(it) == 0 {
			out = append(out, -1)
			continue
		}
		for _, s := range it {
			buf = append(buf, s...)
			buf = append(buf, ',')
		}
		out = append(out, checksum(buf))
	}
	return out
}

// eligible with a range over the grown buffer and string conversion.
func joined(items [][]string) []string {
	var out []string
	for _, it := range items {
		var buf []byte
		for _, s := range it {
			buf = append(buf, s...)
		}
		n := 0
		for range buf {
			n++
		}
		out = append(out, fmt.Sprint(n, string(buf)))
	}
	return out
}

// rejected: capacity is observable.
func capObserved(items [][]string) []int {
	var out []int
	for _, it := range items {
		var buf []byte
		for _, s := range it {
			buf = append(buf, s...)
		}
		out = append(out, cap(buf))
	}
	return out
}

// rejected: nil-ness is observable.
func nilObserved(items [][]string) []bool {
	var out []bool
	for _, it := range items {
		var buf []byte
		for _, s := range it {
			buf = append(buf, s...)
		}
		out = append(out, buf == nil)
	}
	return out
}

// rejected: the buffer is kept past the iteration.
func escapes(items [][]string) int {
	for _, it := range items {
		var buf []byte
		for _, s := range it {
			buf = append(buf, s...)
		}
		kept = append(kept, buf)
	}
	return len(kept)
}

// rejected: a callee retains it.
func retainedByCallee(items [][]string) int {
	for _, it := range items {
		var buf []byte
		for _, s := range it {
			buf = append(buf, s...)
		}
		remember(buf)
	}
	return len(sink)
}

// rejected: a callee observes capacity.
func calleeObservesCap(items [][]string) []int {
	var out []int
	for _, it := range items {
		var buf []byte
		for _, s := range it {
			buf = append(buf, s...)
		}
		out = append(out, capOf(buf))
	}
	return out
}

// rejected: reslicing up to a bound can expose stale reused bytes.
func resliceBeyondLen(items [][]string) []int {
	var out []int
	for _, it := range items {
		var buf []byte
		for _, s := range it {
			buf = append(buf, s...)
		}
		out = append(out, checksum(buf[:len(buf)+1]))
	}
	return out
}

// rejected: the append reads the buffer it grows.
func selfAppend(items [][]string) []int {
	var out []int
	for _, it := range items {
		var buf []byte
		for _, s := range it {
			buf = append(buf, s...)
			buf = append(buf, buf...)
		}
		out = append(out, checksum(buf))
	}
	return out
}

// rejected: captured by a closure.
func captured(items [][]string) []int {
	var out []int
	for _, it := range items {
		var buf []byte
		add := func(s string) { buf = append(buf, s...) }
		for _, s := range it {
			add(s)
		}
		out = append(out, checksum(buf))
	}
	return out
}

func data() [][]string {
	var items [][]string
	for i := 0; i < 200; i++ {
		var it []string
		for j := 0; j < i%9; j++ {
			it = append(it, strings.Repeat("x", (i*j)%23))
		}
		if i == 100 {
			it = append(it, strings.Repeat("big", 400)) // a long iteration, then short ones
		}
		items = append(items, it)
	}
	return items
}

func main() {
	items := data()
	var m1, m2 runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&m1)
	l := lines(items)
	runtime.ReadMemStats(&m2)
	fmt.Println("lines", l)
	fmt.Println("allocs", m2.Mallocs-m1.Mallocs)
	fmt.Println("joined", joined(items))
	fmt.Println("capObserved", capObserved(items))
	fmt.Println("nilObserved", nilObserved(items))
	fmt.Println("escapes", escapes(items))
	fmt.Println("retained", retainedByCallee(items))
	fmt.Println("calleeCap", calleeObservesCap(items))
	fmt.Println("reslice", func() (r any) {
		defer func() { r = recover() != nil }()
		return resliceBeyondLen(items)
	}())
	fmt.Println("self", selfAppend(items))
	fmt.Println("captured", captured(items))
}
`

func growthOptions(t *testing.T, dir string, plan bool) (*Result, Options) {
	t.Helper()
	prog, err := load.Load(load.Options{Dir: dir, Patterns: []string{"."}})
	if err != nil {
		t.Fatal(err)
	}
	opts := Options{Growth: true, MaxRetain: 64}
	if plan {
		opts.Appends = appendgen.Analyse(prog, "test")
	}
	res, err := Transform(prog.Packages, opts)
	if err != nil {
		t.Fatal(err)
	}
	return res, opts
}

func line(out, key string) string {
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, key+" ") {
			return l
		}
	}
	return ""
}

func growthSite(res *Result, fn string) *Site {
	for i := range res.Sites {
		if res.Sites[i].Kind == "growth" && res.Sites[i].Function == fn {
			return &res.Sites[i]
		}
	}
	return nil
}

// The rewrite changes allocation behaviour and nothing else: every observable
// result of the program is identical, and the eligible loops allocate far
// less. Everything whose behaviour the rewrite could change is rejected
// with a reason and keeps ordinary allocation.
func TestGrowthReusePreservesBehaviourAndRejectsObservers(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	dir := writeModule(t, growthProgram)
	original := runProgram(t, dir, "")
	if strings.Contains(original, "panic") {
		t.Fatalf("the program itself failed:\n%s", original)
	}
	for _, plan := range []bool{true, false} {
		name := map[bool]string{true: "plan", false: "legacy"}[plan]
		t.Run(name, func(t *testing.T) {
			res, _ := growthOptions(t, dir, plan)
			for _, fn := range []string{"lines", "joined"} {
				if s := growthSite(res, fn); s == nil || !s.Transformed {
					t.Fatalf("%s must be transformed: %+v", fn, s)
				}
			}
			reasons := map[string]string{
				"capObserved":       "capacity is observed",
				"nilObserved":       "nil-ness is observed",
				"escapes":           "",
				"retainedByCallee":  "may retain",
				"calleeObservesCap": "may retain",
				"resliceBeyondLen":  "reslice up to a bound",
				"selfAppend":        "reads the buffer being grown",
				"captured":          "captured",
			}
			for fn, want := range reasons {
				s := growthSite(res, fn)
				if s == nil || s.Transformed || s.Reason == "" || !strings.Contains(s.Reason, want) {
					t.Errorf("%s must be rejected citing %q: %+v", fn, want, s)
				}
			}
			rewritten := runProgram(t, dir, overlayFor(t, res))
			for _, key := range []string{"lines", "joined", "capObserved", "nilObserved", "escapes", "retained", "calleeCap", "reslice", "self", "captured"} {
				if a, b := line(original, key), line(rewritten, key); a == "" || a != b {
					t.Errorf("%s differs:\n  original:  %.200s\n  rewritten: %.200s", key, a, b)
				}
			}
			var before, after int
			if _, err := fmt.Sscanf(line(original, "allocs"), "allocs %d", &before); err != nil {
				t.Fatal(err)
			}
			if _, err := fmt.Sscanf(line(rewritten, "allocs"), "allocs %d", &after); err != nil {
				t.Fatal(err)
			}
			if after*2 > before {
				t.Errorf("the rewrite must remove most growth allocations: %d before, %d after", before, after)
			}
			t.Logf("allocations %d -> %d", before, after)
		})
	}
}

// The retained buffer is bounded: a long iteration's storage is dropped
// rather than kept for every later iteration.
func TestGrowthReuseIsBounded(t *testing.T) {
	dir := writeModule(t, growthProgram)
	res, _ := growthOptions(t, dir, true)
	for path, src := range res.Files {
		text := string(src)
		if !strings.Contains(text, "if cap(alloyGrow) > alloyReuseMaxRetain_0 {") || !strings.Contains(text, "alloyGrow = alloyGrow[:0]") {
			t.Errorf("%s: the rewritten loop must drop oversized storage and reset the length:\n%s", path, text)
		}
		if strings.Count(text, "var alloyGrow") != 2 {
			t.Errorf("%s: each eligible loop gets its own retained variable", path)
		}
	}
}

// The append analysis is the lifetime authority in plan mode: when it
// declines, the backend does not transform even though its own rules would
// accept the loop.
func TestGrowthReuseHonoursTheAnalysisVerdict(t *testing.T) {
	dir := writeModule(t, growthProgram)
	prog, err := load.Load(load.Options{Dir: dir, Patterns: []string{"."}})
	if err != nil {
		t.Fatal(err)
	}
	rep := appendgen.Analyse(prog, "test")
	// Withdraw growth reuse from every site.
	for i := range rep.Sites {
		var keep []appendgen.Strategy
		for _, s := range rep.Sites[i].Eligible {
			if s != appendgen.GrowthReuse {
				keep = append(keep, s)
			}
		}
		rep.Sites[i].Eligible = keep
	}
	res, err := Transform(prog.Packages, Options{Growth: true, Appends: rep, MaxRetain: 64})
	if err != nil {
		t.Fatal(err)
	}
	s := growthSite(res, "lines")
	if s == nil || s.Transformed || !strings.Contains(s.Reason, "append analysis declines growth reuse") {
		t.Fatalf("the analysis verdict must decide in plan mode: %+v", s)
	}
}

const sameLineGrowthProgram = `package main

import "fmt"

func checksum(b []byte) int {
	t := 0
	for _, c := range b {
		t += int(c)
	}
	return t
}

func sameLine(items []string) []int {
	var out []int
	for _, s := range items {
		var buf []byte
		buf = append(buf, s...); buf = append(buf, '!')
		out = append(out, checksum(buf))
	}
	return out
}

func main() { fmt.Println(sameLine([]string{"a", "bb"})) }
`

// Two appends on one source line are distinct sites: the growth join is
// by file:line:column of the append call, so both match their own site
// and the loop transforms. Duplicating one site's position makes the
// join ambiguous and must fail closed rather than pick a match.
func TestGrowthReuseTwoAppendsOnOneLine(t *testing.T) {
	dir := writeModule(t, sameLineGrowthProgram)
	prog, err := load.Load(load.Options{Dir: dir, Patterns: []string{"."}})
	if err != nil {
		t.Fatal(err)
	}
	rep := appendgen.Analyse(prog, "test")
	var sameLineSites int
	for _, s := range rep.Sites {
		if strings.Contains(s.Position, "/main.go:17:") {
			sameLineSites++
		}
	}
	if sameLineSites != 2 {
		t.Fatalf("want two append sites on line 17, got %d: %+v", sameLineSites, rep.Sites)
	}
	res, err := Transform(prog.Packages, Options{Growth: true, Appends: rep, MaxRetain: 64})
	if err != nil {
		t.Fatal(err)
	}
	s := growthSite(res, "sameLine")
	if s == nil || !s.Transformed {
		t.Fatalf("two appends on one line must each join by column and transform: %+v", s)
	}
	// Block growth reuse on the second same-line append only (by its
	// column). A line-only join would conflate the two sites; the
	// column-exact join must decline citing the second site.
	for i := range rep.Sites {
		if strings.Contains(rep.Sites[i].Position, "/main.go:17:40") {
			var keep []appendgen.Strategy
			for _, s := range rep.Sites[i].Eligible {
				if s != appendgen.GrowthReuse {
					keep = append(keep, s)
				}
			}
			rep.Sites[i].Eligible = keep
		}
	}
	res, err = Transform(prog.Packages, Options{Growth: true, Appends: rep, MaxRetain: 64})
	if err != nil {
		t.Fatal(err)
	}
	s = growthSite(res, "sameLine")
	if s == nil || s.Transformed || !strings.Contains(s.Reason, ":17:40") {
		t.Fatalf("blocking only the second append must decline citing its column: %+v", s)
	}
	// Restore eligibility, then duplicate the first same-line site:
	// the join now sees two candidates at one column and must decline
	// as ambiguous.
	for _, site := range rep.Sites {
		if strings.Contains(site.Function, ".sameLine") {
			rep.Sites = append(rep.Sites, site)
			break
		}
	}
	res, err = Transform(prog.Packages, Options{Growth: true, Appends: rep, MaxRetain: 64})
	if err != nil {
		t.Fatal(err)
	}
	s = growthSite(res, "sameLine")
	if s == nil || s.Transformed || !strings.Contains(s.Reason, "ambiguous") {
		t.Fatalf("a duplicated site position must fail closed as ambiguous: %+v", s)
	}
}
