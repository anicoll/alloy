package flow_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/flow"
	"github.com/anicoll/alloy/internal/load"
)

const implicitSrc = `package main

type T struct{ a, b int }

func (t T) M() int { return t.a }

type one struct{ p *int }

var (
	sink  any
	fsink func() int
	ssink string
	bsink []byte
	nsink int
)

func take(any)        {}
func variadic(...any) {}

func closures(n int) {
	x := n
	fsink = func() int { return x } // closure escaping
	g := func() int { return n }    // closure local
	nsink = g()
	t := T{n, n}
	fsink = t.M // closure method value
	h := func() int { return 1 } // none captures nothing
	nsink = h()
}

func boxing(n int, s string, p *int, b byte, z [0]int) {
	sink = n           // boxing escaping
	take(n)            // boxing local
	variadic(n, s)     // boxing variadic
	sink = p           // excluded pointer
	sink = 7           // excluded constant
	sink = struct{}{}  // excluded zero
	sink = b           // excluded byte
	sink = one{p}      // excluded single pointer field
	sink = z // excluded zero
}

func appends(dst, src []byte) []byte {
	var local []byte
	local = append(local, src...) // append local
	nsink = len(local)
	dst = append(dst)         // excluded no elements
	return append(dst, 1) // append returned
}

func others(n int, s string, b []byte, m map[string]int) {
	ssink = s + "x" + s // concat once
	ssink = string(b)   // conversion
	bsink = []byte(s)   // conversion
	nsink = m[string(b)] // excluded lookup
	m[s] = n             // map growth
	lit := map[string]int{"a": n} // excluded literal
	nsink = len(lit)
	go take(p0)
	go variadic()
	go func() {}()
	defer take(p0)
	for i := 0; i < n; i++ {
		defer take(p0)
	}
}

var p0 *int

type big struct{ a, b, c, d int }

func genZero[V any]() {
	var v V
	sink = v // zero generic
}

func allocating(seq func(func(int) bool), m2 map[int]int, f func(), long []byte) {
	var b big
	sink = b // zero aggregate
	small := make(map[int]int, 4)
	small[1] = 1 // small hint
	nsink = len(small)
	bsink = append(bsink[:0:0], "literal"...)
	x := 5
	go take1(x)
	go f()
	s := string(long)
	if s == "a" || s == "b" {
		nsink = 1
	}
	if string(long) == "c" {
		nsink = 2
	}
	for range seq {
		defer f()
	}
}

func take1(int) {}

func gen[V any](v V) { sink = v }

func main() {
	closures(1)
	boxing(1, "s", nil, 1, [0]int{})
	appends(nil, nil)
	others(1, "s", nil, map[string]int{})
	gen(1)
	gen("x")
	gen(p0)
	genZero[big]()
	allocating(nil, nil, nil, nil)
}
`

func implicitProgram(t *testing.T) *flow.Graph {
	t.Helper()
	dir := t.TempDir()
	for name, src := range map[string]string{"go.mod": "module example.com/implicit\n\ngo 1.23\n", "main.go": implicitSrc} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	prog, err := load.Load(load.Options{Dir: dir, Patterns: []string{"."}})
	if err != nil {
		t.Fatal(err)
	}
	return flow.Build(prog)
}

func lineOf(t *testing.T, position string) int {
	t.Helper()
	parts := strings.Split(position, ":")
	if len(parts) < 3 {
		t.Fatalf("position %q has no line and column", position)
	}
	var n int
	if _, err := fmt.Sscan(parts[len(parts)-2], &n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestImplicitInventory checks every inventoried or excluded operation
// against the source line that states what it is.
func TestImplicitInventory(t *testing.T) {
	g := implicitProgram(t)
	sites, excluded := g.ImplicitSites()
	lines := strings.Split(implicitSrc, "\n")
	line := func(position string) string {
		src := strings.TrimSpace(lines[lineOf(t, position)-1])
		code, _, _ := strings.Cut(src, " //")
		return strings.Join(strings.Fields(code), " ")
	}
	var got []string
	ids := map[string]bool{}
	for _, s := range sites {
		if ids[s.ID] {
			t.Errorf("duplicate implicit ID %q", s.ID)
		}
		ids[s.ID] = true
		if s.Position == "" {
			t.Fatalf("no position: %s %v", s.ID, s.Instr)
		}
		got = append(got, fmt.Sprintf("%s %s: %s", s.Function.Name(), s.Class, line(s.Position)))
	}
	for _, e := range excluded {
		if e.Position == "" {
			t.Fatalf("no position: %s %s %s", e.Function, e.Class, e.Reason)
		}
		got = append(got, fmt.Sprintf("%s %s!%s: %s", e.Function.Name(), e.Class, e.Reason, line(e.Position)))
	}
	want := []string{
		"closures closure: fsink = func() int { return x }",
		"closures closure: g := func() int { return n }",
		"closures closure: fsink = t.M",
		"boxing boxing: sink = n",
		"boxing boxing: take(n)",
		"boxing boxing: variadic(n, s)",
		"boxing boxing: variadic(n, s)",
		"boxing boxing!pointer_shaped_value: sink = p",
		"boxing boxing!constant_value: sink = 7",
		"boxing boxing!zero_size_value: sink = struct{}{}",
		"boxing boxing!single_byte_value: sink = b",
		"boxing boxing!zero_size_value: sink = z",
		"boxing boxing!pointer_shaped_value: sink = one{p}",
		"appends append_growth: local = append(local, src...)",
		"appends append_growth!no_appended_elements: dst = append(dst)",
		"appends append_growth: return append(dst, 1)",
		"others string_concat: ssink = s + \"x\" + s",
		"others string_conversion: ssink = string(b)",
		"others string_conversion: bsink = []byte(s)",
		"others string_conversion!zero_copy_conversion: nsink = m[string(b)]",
		"others map_growth: m[s] = n",
		"others map_growth!counted_with_make_map: lit := map[string]int{\"a\": n}",
		"others goroutine_closure: go take(p0)",
		"others boxing!pointer_shaped_value: go take(p0)",
		"others goroutine_closure: go variadic()",
		"others goroutine_closure!no_wrapper_closure: go func() {}()",
		"others defer_record!defer_not_in_loop: defer take(p0)",
		"others boxing!pointer_shaped_value: defer take(p0)",
		"others defer_record: defer take(p0)",
		"others boxing!pointer_shaped_value: defer take(p0)",
		"gen[int] boxing: func gen[V any](v V) { sink = v }",
		"genZero[example.com/implicit.big] boxing: sink = v",
		"allocating boxing: sink = b",
		"allocating map_growth: small[1] = 1",
		"allocating append_growth: bsink = append(bsink[:0:0], \"literal\"...)",
		"allocating goroutine_closure: go take1(x)",
		"allocating goroutine_closure: go f()",
		"allocating string_conversion: s := string(long)",
		"allocating string_conversion!zero_copy_conversion: if string(long) == \"c\" {",
		"allocating$1 defer_record: defer f()",
		"allocating closure: for range seq {",
		"gen[string] boxing: func gen[V any](v V) { sink = v }",
		"gen[*int] boxing!pointer_shaped_value: func gen[V any](v V) { sink = v }",
	}
	sort.Strings(got)
	sort.Strings(want)
	if !slices.Equal(got, want) {
		t.Errorf("inventory:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// TestImplicitSitesLeaveAllocSitesAlone: implicit operations are a separate
// inventory, so the analysed site list holds none of them and its ordinals
// do not move (issue #147).
func TestImplicitSitesLeaveAllocSitesAlone(t *testing.T) {
	g := implicitProgram(t)
	implicit, _ := g.ImplicitSites()
	ids := map[string]bool{}
	for _, s := range implicit {
		ids[s.ID] = true
	}
	for _, s := range g.AllocSites() {
		if ids[s.ID] {
			t.Errorf("implicit ID %q collides with an allocation site", s.ID)
		}
		switch s.Kind {
		case "alloc", "make_slice", "make_map", "make_chan":
		default:
			t.Errorf("AllocSites holds kind %q", s.Kind)
		}
		if want := fmt.Sprintf("#alloc%d@", s.Key.Ordinal); !strings.Contains(s.ID, want) {
			t.Errorf("allocation ID %q does not use the legacy form %q", s.ID, want)
		}
	}
}
