package slotgen_test

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/ownership"
	"github.com/anicoll/alloy/internal/slotgen"
)

const orderHead = `
type cache struct{ slots [4][]byte }

func (c *cache) put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

func (c *cache) putN(i int, v []byte) int { c.put(i, v); return 0 }

func (c *cache) sum(i int) (t int) {
	for _, b := range c.slots[i] {
		t += int(b)
	}
	return t
}

func use(p []byte) int { return int(p[0]) }

var c cache
var a, b = []byte("aaaa"), []byte("bbbb")
`

// old_value_dead holds only if no value that shares storage with an earlier
// slot value is used after a store that can replace it, however the value is
// held and however the store comes to run (issue #171). Each program has one
// way; the accepted ones differ from a declined one in the order or the target
// alone.
func TestOldValueDead(t *testing.T) {
	const (
		late       = slotgen.SurvivingReader
		unknown    = slotgen.ReplacementUnknown
		concurrent = slotgen.ConcurrentAccess
	)
	for name, tc := range map[string]struct{ imports, src, want string }{
		// Ways to hold a value.
		"loaded":                      {"", `func main() { c.put(0, a); o := c.slots[0]; c.put(0, b); use(o) }`, late},
		"loaded, read before":         {"", `func main() { c.put(0, a); o := c.slots[0]; use(o); c.put(0, b) }`, ""},
		"length read after":           {"", `func main() { c.put(0, a); o := c.slots[0]; c.put(0, b); println(len(o)) }`, late}, // harmless, declined by the reader check
		"nil check after":             {"", `func (c *cache) f(p []byte) { c.put(0, b); println(p == nil) }; func main() { c.put(0, a); c.f(b) }`, ""},
		"element read before":         {"", `func main() { c.put(0, a); x := c.slots[0][1]; c.put(0, b); println(x) }`, ""},
		"subslice":                    {"", `func main() { c.put(0, a); o := c.slots[0][1:]; c.put(0, b); use(o) }`, late},
		"written through":             {"", `func main() { c.put(0, a); o := c.slots[0]; c.put(0, b); o[0] = 1 }`, late},
		"held by the caller":          {"", `func (c *cache) f(p []byte) { c.put(0, b); use(p) }; func main() { c.put(0, a); c.f(c.slots[0]) }`, late + " " + slotgen.ReaderUnknown},
		"range over the slots":        {"", `func main() { for _, s := range &c.slots { c.put(0, b); if s != nil { use(s) } } }`, late},
		"range over one slot":         {"", `func main() { c.put(0, a); for i := range c.slots[0] { c.put(i, b) } }`, ""},
		"range over one slot's bytes": {"", `func main() { c.put(0, a); for _, x := range c.slots[0] { c.put(int(x)&3, b) } }`, late},
		"loop carried":                {"", `func main() { c.put(0, a); o := c.slots[0]; for range 3 { use(o); c.put(0, b) } }`, late},
		"pointer compared":            {"", `func main() { c.put(0, a); p := &c.slots[0][0]; c.put(0, b); println(p == &a[0]) }`, late},

		// The variable gets the old value through a pointer, before the only store that names it.
		"stored through a pointer": {"", `func main() { var o, p []byte; q := &o; if len(a) > 9 { q = &p }; c.put(0, a); *q = c.slots[0][:1]; c.put(0, b); use(o); o = c.slots[0]; p = c.slots[0]; use(o); use(p) }`, late},

		// Ways to run the store.
		"recursion":                {"", `func f(n int) { if n == 0 { c.put(0, b); return }; o := c.slots[0]; f(n - 1); use(o) }; func main() { c.put(0, a); f(2) }`, late},
		"deferred":                 {"", `func f() { defer c.put(0, b) }; func main() { c.put(0, a); o := c.slots[0]; f(); use(o) }`, late},
		"deferred by the holder":   {"", `func main() { defer c.put(0, b); c.put(0, a); o := c.slots[0]; use(o) }`, ""},
		"method value":             {"", `func run(f func(int, []byte)) { f(0, b) }; func main() { c.put(0, a); o := c.slots[0]; run(c.put); use(o) }`, unknown},
		"harmless callback":        {"", `func run(f func()) { f() }; func main() { c.put(0, a); o := c.slots[0]; run(func() {}); use(o); c.put(0, b) }`, ""},
		"interface":                {"", `type r interface{ do() }; type t struct{}; func (t) do() { c.put(0, b) }; func run(x r) { x.do() }; func main() { c.put(0, a); o := c.slots[0]; run(t{}); use(o) }`, unknown},
		"interface, other method":  {"", `type r interface{ do() }; type t struct{}; func (t) do() {}; func (t) other() { c.put(0, b) }; func run(x r) { x.do() }; func main() { c.put(0, a); o := c.slots[0]; run(t{}); use(o); t{}.other() }`, ""},
		"library, nested type":     {`import "fmt"`, `type in struct{}; func (in) String() string { c.put(0, b); return "" }; type out struct{ F []in }; func main() { c.put(0, a); o := c.slots[0]; fmt.Println(out{}); use(o) }`, concurrent + " " + unknown},
		"library, two local types": {`import "fmt"`, `type p struct{}; func (p) String() string { c.put(0, b); return "" }; func f() { type t struct{}; fmt.Println(t{}) }; func g() { type t struct{ p }; fmt.Println(t{}) }; func main() { c.put(0, a); f(); o := c.slots[0]; g(); use(o) }`, concurrent + " " + unknown},
		"library, harmless type":   {`import "fmt"`, `type t struct{}; func (t) String() string { return "" }; func main() { c.put(0, a); o := c.slots[0]; fmt.Println(t{}); use(o); c.put(0, b) }`, ""},
		"goroutine, interface":     {"", `type r interface{ do() }; type t struct{}; func (t) do() { c.put(0, b) }; func run(x r) { x.do() }; func main() { c.put(0, a); go run(t{}); println(c.sum(0)) }`, concurrent},

		// Order within one statement is the compiler's.
		"operand before the call": {"", `func main() { c.put(0, a); o := c.slots[0]; println(int(o[0]) + c.putN(0, b)) }`, late},
		"statement before":        {"", `func main() { c.put(0, a); o := c.slots[0]; x := int(o[0]); println(x + c.putN(0, b)) }`, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rep := forRewrite(t, map[string]string{"main.go": "package main\n\n" + tc.imports + "\n" + orderHead + tc.src + "\n"})
			if len(rep.Sites) != 1 {
				t.Fatalf("%d sites", len(rep.Sites))
			}
			s := rep.Sites[0]
			got := codes(s)
			// What the readers' own classes and the shared facts say besides
			// is not the subject here.
			for _, x := range []string{slotgen.ReaderRetains} {
				delete(got, x)
			}
			if g := strings.Join(slices.Sorted(maps.Keys(got)), " "); g != strings.Join(slices.Sorted(slices.Values(strings.Fields(tc.want))), " ") {
				t.Errorf("blockers %q, want %q", g, tc.want)
			}
			if s.Decision.Authorised() != (tc.want == "") {
				t.Errorf("authorised %v", s.Decision.Authorised())
			}
			for _, o := range s.Decision.Record("").Obligations {
				if o.Name == ownership.OldValueDead && (o.Status == ownership.Open) != (tc.want != "") {
					t.Errorf("old_value_dead is %s: %v", o.Status, o.Evidence)
				}
			}
		})
	}
}

// Code that calls a package may pass in a function that comes back, so a
// container in a library is judged with a program that uses it.
func TestLibraryCallersCount(t *testing.T) {
	lib := "package lib\n" + strings.ReplaceAll(orderHead, "\nvar c cache", "\nvar c cache\n\nfunc Put(v []byte) { c.put(0, v) }\n\nfunc With(f func()) int { o := c.slots[0]; f(); return use(o) }\n")
	files := map[string]string{"lib/lib.go": lib, "main.go": "package main\n\nimport \"example.com/m/lib\"\n\nfunc main() { lib.Put([]byte(\"a\")); lib.With(func() { lib.Put([]byte(\"b\")) }) }\n"}
	for _, tc := range []struct{ dir, want string }{{".", slotgen.ReplacementUnknown}, {"lib", ownership.CallersNotAnalysed}} {
		all := maps.Clone(files)
		if tc.dir == "lib" {
			all = map[string]string{"main.go": lib}
		}
		rep := forRewrite(t, all, "./...")
		if got := codes(rep.Sites[0]); !got[tc.want] || len(rep.Sites[0].Eligible) != 0 {
			t.Errorf("%s: %+v, want %s", tc.dir, rep.Sites[0].Blockers, tc.want)
		}
	}
}
