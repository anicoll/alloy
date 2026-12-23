package ownership

import (
	"strings"
	"testing"
	"unsafe"
)

type comment struct {
	Author string
	Score  int
	Text   string
}

type post struct {
	ID       int
	Title    string
	Tags     []string
	Comments []comment
	Meta     map[string]string
	Parent   *post
	Extra    any
}

func bytesAt(t *testing.T, tr *Tree, path string) int64 {
	t.Helper()
	n := tr.Find(path)
	if n == nil {
		t.Fatalf("no node %q in %v", path, paths(tr))
	}
	return n.Bytes
}

func paths(tr *Tree) []string {
	var out []string
	for _, n := range tr.Flat() {
		out = append(out, n.Path)
	}
	return out
}

// Storage is attributed to the field that owns it: a slice's capacity (not
// its length) times the element size, and string bytes, at exact values.
func TestMeasureAttributesStorageToFields(t *testing.T) {
	cs := make([]comment, 2, 5)
	cs[0] = comment{Author: strings.Repeat("a", 7), Text: strings.Repeat("t", 11)}
	cs[1] = comment{Author: strings.Repeat("b", 3)}
	tags := make([]string, 0, 4)
	tags = append(tags, strings.Repeat("x", 5), strings.Repeat("y", 6))
	p := &post{Title: strings.Repeat("T", 9), Tags: tags, Comments: cs}

	tr := Measure(p)
	want := map[string]int64{
		"post.Title":             9,
		"post.Tags":              4 * int64(unsafe.Sizeof("")),
		"post.Tags[]":            11,
		"post.Comments":          5 * int64(unsafe.Sizeof(comment{})),
		"post.Comments[].Author": 10,
		"post.Comments[].Text":   11,
		"post.Meta":              0,
		"post.Parent":            0,
		"post.ID":                0,
	}
	for path, b := range want {
		if got := bytesAt(t, tr, path); got != b {
			t.Errorf("%s: got %d bytes, want %d", path, got, b)
		}
	}
	var sum int64
	for _, b := range want {
		sum += b
	}
	if tr.TotalBytes != sum {
		t.Errorf("total %d, want %d: no storage may be counted outside the fields", tr.TotalBytes, sum)
	}
}

// Two fields that share one backing array or one string are counted once:
// the first path owns it, the second reports it as shared.
func TestSharedStorageIsCountedOnce(t *testing.T) {
	backing := make([]string, 3, 3)
	backing[0] = strings.Repeat("s", 8)
	shared := strings.Repeat("z", 20)
	backing[1], backing[2] = shared, shared
	type pair struct {
		A []string
		B []string
	}
	tr := Measure(&pair{A: backing, B: backing[:2]})
	a, b := tr.Find("pair.A"), tr.Find("pair.B")
	if a.Bytes != 3*int64(unsafe.Sizeof("")) || b.Bytes != 0 || b.SharedBytes == 0 {
		t.Errorf("shared backing: A=%+v B=%+v", a, b)
	}
	if got := bytesAt(t, tr, "pair.A[]"); got != 8+20 {
		t.Errorf("the shared string bytes are counted once: %d", got)
	}
	if tr.TotalAlloc != 1+2 {
		t.Errorf("allocations: want the backing array and two distinct strings, got %d", tr.TotalAlloc)
	}
}

// A pointer's target, an interface's dynamic value and a map's entries are
// followed; a nil or empty value owns nothing; a cyclic structure terminates.
func TestPointersInterfacesMapsAndCycles(t *testing.T) {
	inner := &post{Title: "inner-title"}
	p := &post{Parent: inner, Extra: []int{1, 2, 3}, Meta: map[string]string{"k": "vvvv", "kk": "v"}}
	tr := Measure(p)
	if got := bytesAt(t, tr, "post.Parent"); got != int64(unsafe.Sizeof(post{})) {
		t.Errorf("pointer target: %d", got)
	}
	if got := bytesAt(t, tr, "post.Parent*.Title"); got != int64(len("inner-title")) {
		t.Errorf("a field behind a pointer is attributed by path: %d", got)
	}
	if got := bytesAt(t, tr, "post.Extra"); got != 3*int64(unsafe.Sizeof(0)) {
		t.Errorf("interface dynamic slice: %d", got)
	}
	m := tr.Find("post.Meta")
	if !m.Estimated || m.Bytes == 0 {
		t.Errorf("a map's storage is an estimate: %+v", m)
	}
	if bytesAt(t, tr, "post.Meta[key]") != 3 || bytesAt(t, tr, "post.Meta[value]") != 5 {
		t.Errorf("map keys and values: %d %d", bytesAt(t, tr, "post.Meta[key]"), bytesAt(t, tr, "post.Meta[value]"))
	}

	cyc := &post{Title: "loop"}
	cyc.Parent = cyc
	if cr := Measure(cyc); cr.TotalBytes == 0 {
		t.Error("a cyclic value must still be measured")
	}

	empty := Measure(&post{Tags: []string{}, Comments: nil, Meta: map[string]string{}})
	if empty.TotalBytes != 0 && empty.Find("post.Comments").Bytes != 0 {
		t.Errorf("nil owns nothing: %d", empty.TotalBytes)
	}
}

// The walk is deterministic: map iteration order does not change the tree.
func TestMeasureIsDeterministic(t *testing.T) {
	build := func() *Tree {
		m := map[string]string{}
		for _, k := range []string{"a", "bb", "ccc", "dddd", "eeeee"} {
			m[k] = strings.Repeat(k, 3)
		}
		return Measure(&post{Meta: m})
	}
	first := build()
	for i := 0; i < 20; i++ {
		if got := build(); got.TotalBytes != first.TotalBytes || strings.Join(paths(got), "|") != strings.Join(paths(first), "|") {
			t.Fatalf("run %d differs", i)
		}
	}
}

// A pointer that points to itself has no end to walk to.
func TestMeasurePointerToItself(t *testing.T) {
	type P *P
	var p P
	p = &p
	if tr := Measure(p); tr.Root == nil {
		t.Error("no root")
	}
}
