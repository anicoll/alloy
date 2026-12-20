package typedreset

import (
	"encoding/json"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"testing"
)

const src = `package p

import (
	"sync"
	"sync/atomic"
	"unsafe"
)

type Scalars struct{ A int; B float64; C bool }
type Strs struct{ Name string; Tags []string }
type Rec struct {
	ID   int
	Name string
	Data []byte
	Next *Rec
	Any  interface{}
	Fn   func()
	M    map[string]int
	Arr  [3]*int
	Grid [2][2]int
}
type WithChan struct{ C chan int }
type WithMutex struct{ Mu sync.Mutex; N int }
type WithAtomic struct{ N atomic.Int64 }
type WithUnsafe struct{ P unsafe.Pointer }
type Nested struct{ Inner struct{ Mu sync.RWMutex } }
type Locker struct{ n int }
func (l *Locker) Lock()   {}
func (l *Locker) Unlock() {}
type Tree struct{ Left, Right *Tree; V int }
type Finalized struct{ P *int }
`

func typesOf(t *testing.T) map[string]types.Type {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "p.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	conf := types.Config{Importer: importer.ForCompiler(fset, "source", nil)}
	pkg, err := conf.Check("p", fset, []*ast.File{f}, nil)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]types.Type{}
	for _, n := range pkg.Scope().Names() {
		out[n] = pkg.Scope().Lookup(n).Type()
	}
	return out
}

func find(n *Node, path string) *Node {
	if n.Path == path {
		return n
	}
	for _, c := range n.Children {
		if f := find(c, path); f != nil {
			return f
		}
	}
	return nil
}

// Each position of a record gets the action that clears what it holds.
func TestRecordResetActions(t *testing.T) {
	ts := typesOf(t)
	r := For(ts["Rec"], Options{})
	if !r.Supported() || !r.PointerContaining {
		t.Fatalf("Rec must be supported and pointer containing: %+v", r.Declines)
	}
	want := map[string]string{
		"ID": ActAssignZero, "Name": ActEmptyString, "Data": ActDropSlice, "Data[]": ActAssignZero,
		"Next": ActClearReference, "Any": ActClearInterface, "Fn": ActClearReference,
		"M": ActDropMap, "Arr": ActZeroArray, "Arr[]": ActClearReference, "Grid": ActZeroArray,
	}
	for path, act := range want {
		n := find(r.Root, path)
		if n == nil || n.Action != act {
			t.Errorf("%s: %+v, want %s", path, n, act)
		}
	}
	if find(r.Root, "Grid").Pointers {
		t.Error("an array of ints holds no references")
	}
	if find(r.Root, "Next.ID") != nil {
		t.Error("a pointer is cleared; its pointee is not ours and is not walked")
	}
	if r.Root.Action != ActWholeValue {
		t.Errorf("struct root: %s", r.Root.Action)
	}
	for _, want := range []string{"clear_obsolete_references", "no_hidden_references_in_unused_capacity", "preserve_nil_versus_empty"} {
		var ok bool
		for _, o := range r.Obligations {
			ok = ok || o == want
		}
		if !ok {
			t.Errorf("missing obligation %s: %v", want, r.Obligations)
		}
	}
}

func TestPointerFreeTypeHasNoClearingObligation(t *testing.T) {
	r := For(typesOf(t)["Scalars"], Options{})
	if !r.Supported() || r.PointerContaining {
		t.Fatalf("%+v", r)
	}
	for _, o := range r.Obligations {
		if o == "clear_obsolete_references" {
			t.Error("a pointer-free type owes no reference clearing")
		}
	}
	if !For(typesOf(t)["Strs"], Options{}).PointerContaining {
		t.Error("strings and slices hold references")
	}
}

// Unsupported types decline with a stable code and the position that caused
// it, however deeply it is nested.
func TestUnsupportedTypesAreDeclined(t *testing.T) {
	ts := typesOf(t)
	cases := map[string]struct{ code, path string }{
		"WithChan":   {DeclineChannel, "C"},
		"WithMutex":  {DeclineSync, "Mu"},
		"WithAtomic": {DeclineSync, "N"},
		"WithUnsafe": {DeclineUnsafe, "P"},
		"Nested":     {DeclineSync, "Inner.Mu"},
		"Locker":     {DeclineNoCopy, ""},
	}
	for name, c := range cases {
		r := For(ts[name], Options{})
		if r.Supported() {
			t.Errorf("%s must be declined", name)
			continue
		}
		var hit bool
		for _, d := range r.Declines {
			hit = hit || (d.Code == c.code && d.Path == c.path)
		}
		if !hit {
			t.Errorf("%s: want %s at %q, got %+v", name, c.code, c.path, r.Declines)
		}
		if len(r.Obligations) != 0 {
			t.Errorf("%s: a declined type carries no obligations", name)
		}
	}
	r := For(ts["Finalized"], Options{Finalized: map[string]bool{ts["Finalized"].String(): true}})
	if r.Supported() || r.Declines[0].Code != DeclineFinalizer {
		t.Errorf("a finalized type is declined: %+v", r.Declines)
	}
}

// A recursive type terminates, and clears the reference rather than walking
// into the pointee.
func TestRecursiveTypeTerminates(t *testing.T) {
	r := For(typesOf(t)["Tree"], Options{})
	if !r.Supported() || find(r.Root, "Left").Action != ActClearReference || len(r.Root.Children) != 3 {
		t.Errorf("%+v", r.Root)
	}
	if _, err := json.Marshal(r); err != nil {
		t.Fatal(err)
	}
}

// The four ways to "empty" a slice are different observable operations. The
// reset table above picks per case because of these differences; this pins
// them so a change in Go's behaviour or in the table is noticed.
func TestSliceResetFormsAreObservablyDifferent(t *testing.T) {
	type obs struct {
		isNil bool
		l, c  int
		stale bool // a pointer is still reachable through the old backing array
	}
	mk := func() ([]*int, *int) {
		v := new(int)
		s := make([]*int, 2, 8)
		s[0], s[1] = v, v
		return s, v
	}
	observe := func(s []*int) obs {
		o := obs{isNil: s == nil, l: len(s), c: cap(s)}
		if cap(s) > 0 {
			o.stale = s[:1][0] != nil
		}
		return o
	}
	s1, _ := mk()
	s1 = nil
	s2, _ := mk()
	s2 = s2[:0]
	s3, _ := mk()
	clear(s3)
	s4, _ := mk()
	s4 = make([]*int, 0)
	got := []obs{observe(s1), observe(s2), observe(s3), observe(s4)}
	want := []obs{
		{isNil: true},             // x = nil: nil, no capacity
		{l: 0, c: 8, stale: true}, // x = x[:0]: capacity kept and the old pointers with it
		{l: 2, c: 8},              // clear(x): length kept, elements zeroed
		{l: 0, c: 0},              // make([]T, 0): non-nil, empty, no capacity
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("form %d: got %+v want %+v", i, got[i], want[i])
		}
	}
	if got[0] == got[3] || got[1] == got[2] {
		t.Error("the reset forms must be distinguishable")
	}
}
