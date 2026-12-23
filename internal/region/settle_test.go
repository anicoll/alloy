package region_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/region"
)

// regionsOf analyses a program and returns the plans of its regions.
func regionsOf(t *testing.T, src string) []region.Plan {
	t.Helper()
	dir := t.TempDir()
	for name, text := range map[string]string{"go.mod": "module m\n\ngo 1.24\n", "main.go": src} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	prog, err := load.Load(load.Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	return region.Analyse(prog, "test").Regions
}

// cohortsOf analyses a program and returns the variables in the cohorts of main,
// and "eligible" for each cohort that is.
func cohortsOf(t *testing.T, src string) []string {
	t.Helper()
	lines := strings.Split(src, "\n")
	var out []string
	for _, p := range regionsOf(t, src) {
		if p.Kind != region.KindCohort || p.Function != "m.main" {
			continue
		}
		if p.Properties.Eligibility == region.Eligible {
			out = append(out, "eligible")
		}
		for _, m := range p.Members {
			var line int
			if _, err := fmt.Sscanf(m.Position[strings.LastIndex(m.Position, "main.go:"):], "main.go:%d:", &line); err != nil {
				t.Fatal(err)
			}
			name, _, _ := strings.Cut(strings.TrimSpace(lines[line-1]), " ")
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// A recursion hands an argument on until it is known where every one of them
// ends up, however many calls that takes. What it hands to itself for ever stays
// declined. A recursion elsewhere in the program changes nothing.
func TestRecursionSettles(t *testing.T) {
	const head = `package main

var kept, spare []byte
var at *[]byte
var I int

func ref[T any](x T) *T { return &x }
func deref[T any](p *T) T { return *p }

// The arguments change places at every level, through variables or not, so what
// a level says of the first is what the last one said of the second.
func turn(a, b []byte, c *[]byte, d int) []byte {
	low(turn(turn(*(*ref(&b)), (*c)[0:], &kept, d-1), pick(I%3 == 0, kept, deref(&a)), *ref(&a), d-1))
	return b[:2]
}
func low(a []byte) { var v []byte; if I == 2 { *ref(deref(ref(&v))) = ref(a) } }
func pick[T any](c bool, a, b T) T { if c { return a }; return b }

// Only the fourth level keeps its first argument.
func shift(a, b, c, d []byte, n int) {
	if n == 0 { kept = a; return }
	shift(b, c, d, nil, n-1)
}
// No level keeps anything, and the last argument falls out at the first place.
func drop(a, b, c, d []byte, n int) int {
	if n == 0 { return 0 }
	return drop(b, c, d, nil, n-1)
}
func even(a []byte, n int) []byte { if n == 0 { return a }; return odd(nil, a, n-1) }
func odd(_, a []byte, n int) []byte { if n == 0 { return spare }; return even(a, n-1) }
func round(p *[]byte, n int) *[]byte { if n == 0 { return p }; return round(p, n-1) }
func made(n int) *[]byte { if n == 0 { return new([]byte) }; return made(n-1) }
func there(p *[]byte, n int) *[]byte { if n == 0 { return p }; return back(p) }
func back(p *[]byte) *[]byte { there(nil, 0); return p }
func fill(p *[][]byte, v []byte, n int) { if n == 0 { *p = append(*p, v); return }; fill(p, v, n-1) }
func sum(b []byte, n int) int { if n == 0 { return 0 }; return int(b[n-1]) + sum(b, n-1) }
func total(b []byte) int { t := 0; for _, x := range b { t += int(x) }; return t }
func size() int { return 3 }

func main() {
	var got [][]byte
	turn(nil, nil, nil, 0)
	for i := range 3 {
		x := make([]byte, size())
		y := make([]byte, size())
		z := make([]byte, size())
		x[0], y[0] = 1, byte(i)
		println(total(x), total(z))
		`
	for _, tc := range []struct {
		name, body string
		with       bool // y is in a cohort as well
	}{
		{"not passed on", `println(total(y))`, true},
		{"falls out of the recursion", `println(drop(nil, nil, nil, y, 5))`, true},
		{"kept at the fourth level", `shift(nil, nil, nil, y, 3)`, false},
		{"stored by the last level", `fill(&got, y, 2)`, false},
		{"returned by one of two", `println(len(even(y, 1)))`, false},
		{"returned by one of two and kept", `if i == 0 { kept = even(y, 0) }`, false},
		{"stored in what one of two returns", `var v []byte; *there(&v, 1) = y; println(total(v))`, true},
		{"stored in what a recursion returns", `var v []byte; *round(&v, 1) = y; println(total(v))`, false},
		{"stored in what a recursion makes", `v := made(1); *v = y; println(total(*v))`, false},
		{"passed on for ever", `println(sum(y, 1))`, false},
		{"in a recursion that never settled", `turn(y, y, &y, 0)`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := members(cohortsOf(t, head+tc.body+"\n\t}\n\tprintln(len(got))\n}\n"))
			want := []string{"x", "z"}
			if tc.with {
				want = []string{"x", "y", "z"}
			}
			if !slices.Equal(got, want) {
				t.Errorf("cohort of %v, want %v", got, want)
			}
		})
	}
}

// The work grows with the program and not with its square: every function is
// summarised after its callees, and a recursion settles by itself.
func TestSummariesScale(t *testing.T) {
	var b strings.Builder
	b.WriteString("package main\n\nfunc size() int { return 3 }\nfunc f0(b []byte) int { return len(b) }\n")
	const n = 1200
	for i := 1; i <= n; i++ {
		// A chain of calls, and on every link two functions that call each other.
		fmt.Fprintf(&b, "func f%d(b []byte) int { return f%d(b) + g%d(nil, b, 1) }\n", i, i-1, i)
		fmt.Fprintf(&b, "func g%d(a, b []byte, n int) int { p := &a; if n == 0 { return len(*p) }; return h%d(b, nil, n-1) }\n", i, i)
		fmt.Fprintf(&b, "func h%d(a, b []byte, n int) int { if n == 0 { return len(a) }; return g%d(b, nil, n) }\n", i, i)
	}
	fmt.Fprintf(&b, "func main() {\n\tfor range 3 {\n\t\tx := make([]byte, size())\n\t\ty := make([]byte, size())\n\t\tprintln(f%d(x), f%d(y))\n\t}\n}\n", n, n)
	start := time.Now()
	if got := members(cohortsOf(t, b.String())); !slices.Equal(got, []string{"x", "y"}) {
		t.Errorf("cohort of %v, want x and y", got)
	}
	t.Logf("%v", time.Since(start))
	if d := time.Since(start); d > 20*time.Second {
		t.Errorf("%d functions took %v", 3*n, d)
	}
}

// Every node of f leads to every other, and most calls let all of them go in
// several ways. The report and the time grow with the function, not with its square.
func TestReportOfADenseFunction(t *testing.T) {
	report := func(n int) (size, declines int, d time.Duration) {
		var b strings.Builder
		b.WriteString(`package main

type T struct { next *T; m map[*T]*T; v []*T }

var kept, spare *T
var hook func(*T)

func size() int { return 3 }
func all(a, b *T) *T {
	a.next.next = b.next; b.m[a] = a.next; a.v = append(a.v, b.v...); a.v[0].next = &T{next: b}
	if a == b { kept = a; hook(b.next) }
	if a.next == b { spare = b.next; go hook(a) }
	return a.next
}
func f(p *T) {
`)
		for i := range n {
			fmt.Fprintf(&b, "\tx%d := &T{next: p}\n\tp = all(x%d, all(p, x%d))\n", i, i, i/2)
		}
		b.WriteString("}\nfunc main() { f(&T{}) }\n")
		dir := t.TempDir()
		for name, text := range map[string]string{"go.mod": "module m\n\ngo 1.24\n", "main.go": b.String()} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		prog, err := load.Load(load.Options{Dir: dir})
		if err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		rep := region.Analyse(prog, "test")
		d = time.Since(start)
		for _, p := range rep.Regions {
			declines = max(declines, len(p.Declines))
		}
		text, err := json.Marshal(rep)
		if err != nil {
			t.Fatal(err)
		}
		return len(text), declines, d
	}
	size, declines, d := report(40)
	t.Logf("%d bytes, %d declines, %v", size, declines, d)
	if declines == 0 || declines > 100 {
		t.Errorf("%d declines of one region", declines)
	}
	if size > 4<<20 || d > 20*time.Second {
		t.Errorf("%d bytes in %v", size, d)
	}
}

// A deferred call has no result to name what it stores after.
func TestDeferredCallStoresWhatItAllocates(t *testing.T) {
	got := cohortsOf(t, `package main

type cell struct{ v []byte }

func fill(c *cell) { c.v = make([]byte, size()) }
func size() int { return 3 }

func main() {
	for range 3 {
		x := make([]byte, size())
		y := make([]byte, size())
		x[0], y[0] = 1, 2
		defer fill(&cell{})
	}
}
`)
	if !slices.Contains(got, "x") || !slices.Contains(got, "y") {
		t.Errorf("cohort of %v, want x and y", got)
	}
}

func members(cohorts []string) []string {
	return slices.DeleteFunc(cohorts, func(s string) bool { return s == "eligible" })
}

// What a callee allocates and stores in a variable is no allocation of the
// caller's: it does not put a member with pointers into the cohort.
func TestMemoryOfACalleeInAVariable(t *testing.T) {
	got := cohortsOf(t, `package main

func alloc(p **[]byte) { *p = new([]byte) }
func size() int { return 3 }

func main() {
	for range 3 {
		x := make([]byte, size())
		y := make([]byte, size())
		x[0], y[0] = 1, 2
		var q *[]byte
		alloc(&q)
		println(q != nil, x[0], y[0])
	}
}
`)
	if want := []string{"eligible", "x", "y"}; !slices.Equal(got, want) {
		t.Errorf("cohort of %v, want %v", got, want)
	}
}

// What is loaded through a parameter has another type than the parameter. It keeps
// its way through a variable, so an argument that comes back is known to.
func TestLoadedThroughAParameterAndAVariable(t *testing.T) {
	got := cohortsOf(t, `package main

type list struct { next *list; b []byte }

func first(p *[]byte) []byte { c := *p; d := &c; return *d }
func second(p *list) []byte { c := p.next.b; d := &c; return *d }
func third(p map[int]func() []byte) []byte { c := p[0](); d := &c; return *d }
func size() int { return 3 }

func main() {
	o := make([]byte, 3)
	for i := range 5 {
		x := make([]byte, size())
		y := make([]byte, size())
		a := make([]byte, size())
		b := make([]byte, size())
		c := make([]byte, size())
		x[0], y[0] = 1, 2
		println(o[0], x[0], y[0])
		if i == 1 { o = first(&a) }
		if i == 2 { o = second(&list{next: &list{b: b}}) }
		if i == 3 { o = third(map[int]func() []byte{0: func() []byte { return c }}) }
	}
}
`)
	if want := []string{"eligible", "x", "y"}; !slices.Equal(got, want) {
		t.Errorf("cohort of %v, want %v", got, want)
	}
}
