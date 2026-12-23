package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/testexec"
)

const placeHelpers = `package main

type T struct {
	d    []byte
	n    int
	next *T
	v    struct{ d []byte }
}

type Buf []byte

type S struct {
	b Buf
	e error
	f func()
	c chan int
	a any
}

var sink byte
var g = T{d: make([]byte, 4)}

func fresh() []byte  { b := make([]byte, 4); return b }
func newT() *T       { return &T{d: make([]byte, 4)} }
func use(b []byte)   { sink = b[0] }
func zero() int      { return 0 }
func (t *T) fill()   { t.d = make([]byte, 4) }
func (t *T) drop()   { t.d = nil }
`

// The reference a take method returns is a gap by itself.
const takeHelpers = `func (t *T) take() []byte { x := t.d; t.d = nil; return x }
func (t *T) takeNamed() (x []byte) { x, t.d = t.d, nil; return }
`

const lockedMapHelpers = `
type lockedMap struct {
	mu sync.Mutex
	m  map[int]*T
}

func (l *lockedMap) get() map[int]*T { return l.m }
func (l *lockedMap) fill() {
	for i := range 100000 {
		l.mu.Lock()
		l.m[i%100] = nil
		l.mu.Unlock()
	}
}
`

// placePrograms allocate storage straight into a field or an element. want is
// the violation of a faulty program, the gap of one that is not followed, or ""
// for a complete run without a violation. A gap means no violation either.
var placePrograms = map[string]struct{ body, violation, gap string }{
	// Setting the place to nil releases its storage.
	"field":         {"s := &T{}; s.d = make([]byte, 4); d := s.d; s.d = nil; d[0] = 1", "use_after_free", ""},
	"nested_field":  {"s := &T{}; s.v.d = make([]byte, 4); d := s.v.d; s.v.d = nil; use(d)", "use_after_free", ""},
	"literal":       {"s := &T{d: make([]byte, 4)}; d := s.d; s.d = nil; d[0] = 1", "use_after_free", ""},
	"constructor":   {"s := newT(); d := s.d; s.d = nil; d[0] = 1", "use_after_free", ""},
	"package_var":   {"d := g.d; g.d = nil; d[0] = 1", "use_after_free", ""},
	"map_value":     {"m := map[int][]byte{}; m[0] = make([]byte, 4); d := m[0]; m[0] = nil; d[0] = 1", "use_after_free", ""},
	"interface":     {"m := map[int]any{}; m[0] = &T{}; p := m[0].(*T); m[0] = nil; p.n = 1", "use_after_free", ""},
	"appended":      {"var a []*T; a = append(a, &T{}, new(T)); p := a[1]; a[1] = nil; p.n = 1", "use_after_free", ""},
	"pointer":       {"p := new([]byte); *p = make([]byte, 4); d := *p; *p = nil; d[0] = 1", "use_after_free", ""},
	"converted_nil": {"s := &T{}; s.d = make([]byte, 4); d := s.d; s.d = []byte(nil); d[0] = 1", "use_after_free", ""},
	"in_method":     {"s := &T{}; s.fill(); d := s.d; s.drop(); d[0] = 1", "use_after_free", ""},
	// Any variable that holds the storage is observed.
	"interior":     {"s := &T{}; s.d = make([]byte, 4); p := &s.d[2]; s.d = nil; *p = 1", "use_after_free", ""},
	"struct_copy":  {"s := &T{}; s.d = make([]byte, 4); t := *s; s.d = nil; t.d[0] = 1", "use_after_free", ""},
	"closure":      {"s := &T{}; s.d = make([]byte, 4); d := s.d; f := func() { d[0] = 1 }; s.d = nil; f()", "use_after_free", ""},
	"range_value":  {"a := [][]byte{make([]byte, 1)}; for i, b := range a { a[i] = nil; b[0] = 1 }", "use_after_free", ""},
	"range_over":   {"s := &T{}; s.d = make([]byte, 4); d := s.d; s.d = nil; for _, x := range d { sink = x }", "use_after_free", ""},
	"slice_arg":    {"s := &T{}; s.d = make([]byte, 4); d := s.d; s.d = nil; copy(d[1:], \"x\")", "use_after_free", ""},
	"swapped_out":  {"s := &T{}; s.d = make([]byte, 4); var d []byte; d, s.d = s.d, nil; d[0] = 1", "use_after_free", ""},
	"other_name":   {"s := &T{}; s.d = make([]byte, 4); d := s.d; { d := 3; _ = d }; s.d = nil; d[0] = 1", "use_after_free", ""},
	"append_place": {"s := &T{}; s.d = make([]byte, 2, 8); d := s.d; d = append(d, 1); s.d = nil; d[0] = 1", "use_after_free", ""},
	"unordered": {"s := &T{}; s.d = make([]byte, 4); c := make(chan int, 1); go func() { s.d[0] = 1; c <- 1 }(); for len(c) == 0 { }; s.d = nil",
		"unsynchronized_release", ""},

	// Correct programs.
	"plain_use":     {"s := &T{}; s.d = make([]byte, 4); s.d[0] = 1; use(s.d)", "", ""},
	"reused_field":  {"s := &T{}; for i := range 3 { s.d = make([]byte, 4); s.d[i] = 1; use(s.d); s.d = nil }", "", ""},
	"callee_result": {"s := &T{}; s.d = fresh(); s.d[0] = 1", "", ""},
	"variable_ends": {"s := &T{}; { s.d = make([]byte, 4); d := s.d; d[0] = 1; d = nil; _ = d }; s.d[0] = 1", "", ""},
	"grown_copy":    {"s := &T{}; s.d = make([]byte, 2); d := s.d; d = append(d, 1); s.d[0] = 1; s.d = nil; d[0] = 1", "", ""},
	"synchronized":  {"s := &T{}; s.d = make([]byte, 4); c := make(chan int); go func() { s.d[0] = 1; c <- 1 }(); <-c; s.d = nil", "", ""},
	"short_circuit": {"var s *T; ok := s != nil && s.next.d[0] == 1; _ = ok; var t T; ok = t.next != nil && t.next.d[0] == 1", "", ""},
	"same_name":     {"s := &T{}; s.d = make([]byte, 4); var d []byte; d, s.d = s.d, nil; _ = d", "", ""},
	"nothing_held":  {"s := &T{}; s.next = nil; s.d = nil; m := map[int]*T{}; m[0] = nil", "", ""},
	"no_storage":    {"s := &S{}; s.f = zeroFunc; s.f = nil; s.c = make(chan int); s.c = nil; s.e = nil", "", ""},
	"not_evaluated": {"s := &T{}; s.d = make([]byte, 4); d := s.d; s.d = nil; ok := s.d == nil || d[0] == 1; _ = ok", "", ""},
	"table":         {"a := map[string]*T{\"a\": {d: []byte(\"a\")}}; n := len(a[\"a\"].d); _ = n", "", ""},
	"field_names":   {"any, true := 1, 2; s := &T{}; s.v.d = make([]byte, 4); s.v.d[0] = byte(any + true)", "", ""},
	"nil_spread":    {"a := append([]int{1}, nil...); a[0] = 2", "", "storage generation not tracked"},
	// Observing an element must not copy the array around it.
	"large_array": {"s := &struct{ a [1 << 20]byte }{}; var b [1 << 20]byte; for i := range 1 << 18 { s.a[i] = 1; b[i] = 1 }", "", ""},
	// Assigning new storage is not a release point.
	"overwritten": {"s := &T{}; s.d = make([]byte, 4); d := s.d; s.d = make([]byte, 8); d[0] = 1", "", ""},

	// The place is not the only owner once the reference is handed on.
	"taken":        {"s := &T{}; s.d = make([]byte, 4); d := s.take(); d[0] = 1", "", storedRefGap},
	"taken_named":  {"s := &T{}; s.d = make([]byte, 4); d := s.takeNamed(); d[0] = 1", "", storedRefGap},
	"other_field":  {"s, u := &T{}, &T{}; s.d = make([]byte, 4); u.d = s.d; s.d = nil; u.d[0] = 1; d := u.d; d[0] = 1", "", storedRefGap},
	"put_back":     {"s := &T{}; s.d = make([]byte, 4); d := s.d; s.d = nil; s.d = d; s.d[0] = 1", "", storedRefGap},
	"list_unlink":  {"h := &T{}; h.next = &T{}; h.next.next = &T{}; x := h.next; h.next = x.next; x.next = nil; h.next.n = 1", "", storedRefGap},
	"slice_delete": {"a := [][]byte{make([]byte, 1), make([]byte, 1)}; copy(a, a[1:]); a[1] = nil; a[0][0] = 1", "", "elements copied"},

	"cloned_map": {"m := map[int]*T{}; m[0] = &T{}; c := maps.Clone(m); m[0] = nil; p := c[0]; p.n = 1", "", "was handed on"},
	// Handing a map on must not read it: the lock is not held there.
	"locked_map": {"l := &lockedMap{m: map[int]*T{}}; c := make(chan int); go func() { l.fill(); c <- 1 }(); for range 100000 { l.get() }; <-c", "", storedRefGap},

	// Not followed.
	"imported_nil":   {"s := &struct{ d net.IP }{}; s.d = make(net.IP, 4); d := s.d; s.d = net.IP(nil); d[0] = 1", "", "may be nil"},
	"elided_type":    {"a := []*T{{}, {}}; x := a[0]; a[0] = nil; x.n = 1", "", "was not seen allocated"},
	"variable_owned": {"s := &T{}; s.d = fresh(); d := s.d; s.d = nil; d[0] = 1", "", "belongs to a variable"},
	"computed_place": {"a := []*T{{}}; a[0].d = make([]byte, 4); d := a[0].d; a[zero()].d = nil; d[0] = 1", "", "computed operand"},
	"computed_copy":  {"var a [2][]byte; a[0] = make([]byte, 4); b := a; a[0] = nil; b[zero()][0] = 1", "", "computed operand"},
}

func TestPlacedStorage(t *testing.T) {
	bin := buildGolife(t)
	for name, c := range placePrograms {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			src := placeHelpers
			if strings.Contains(c.body, ".take") {
				src += takeHelpers
			}
			if strings.Contains(c.body, "lockedMap") {
				src += lockedMapHelpers
			}
			for _, pkg := range []string{"maps", "net", "sync"} {
				if strings.Contains(src+c.body, pkg+".") {
					src = strings.Replace(src, "package main\n", "package main\n\nimport \""+pkg+"\"\n", 1)
				}
			}
			src += "func zeroFunc() {}\n\nfunc main() {\n\t" + strings.ReplaceAll(c.body, "; ", "\n\t") + "\n}\n"
			for file, data := range map[string]string{"go.mod": "module r\n\ngo 1.25\n", "main.go": src} {
				if err := os.WriteFile(filepath.Join(dir, file), []byte(data), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			b, _ := testexec.Command(bin, "run", "-shadow=native", "-plan=scope", "-dir", dir, ".").CombinedOutput()
			out := string(b)
			violated, complete := strings.Contains(out, "ALLOY LIFETIME VIOLATION: "), strings.Contains(out, "Analysis complete")
			switch {
			case c.violation != "":
				if !strings.Contains(out, "ALLOY LIFETIME VIOLATION: "+c.violation+" ") {
					t.Errorf("want %s:\n%s", c.violation, out)
				}
			case c.gap != "":
				if violated || complete || !strings.Contains(out, "Analysis incomplete") || !strings.Contains(out, c.gap) {
					t.Errorf("want only the gap %q:\n%s", c.gap, out)
				}
			case !complete:
				t.Errorf("want a complete run without a violation:\n%s", out)
			}
		})
	}
}
