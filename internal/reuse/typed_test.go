package reuse

import (
	"fmt"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/reclaim"
)

const typedProgram = `package main

import (
	"encoding/json"
	"fmt"
	"runtime"
	"strings"
)

type Remark struct {
	Author string
	Text   string
	Score  *int
}

type Doc struct {
	ID      int
	Title   string
	Remarks []Remark
	Meta    map[string]string
	Next    *Doc
}

var docs = []string{
	"{\"ID\":1,\"Title\":\"first\",\"Remarks\":[{\"Author\":\"a\",\"Text\":\"x\",\"Score\":5},{\"Author\":\"b\",\"Text\":\"y\"},{\"Author\":\"c\"}],\"Meta\":{\"k\":\"v\",\"z\":\"w\"}}",
	"{\"ID\":2,\"Remarks\":[{\"Text\":\"only text\"}]}",
	"{\"ID\":3,\"Title\":\"no remarks key\"}",
	"{\"ID\":4,\"Remarks\":null,\"Meta\":{\"q\":\"r\"}}",
	"{\"ID\":5,\"Remarks\":[]}",
	"{\"ID\":6,\"Remarks\":[{},{},{},{},{},{}],\"Title\":\"six\"}",
	"{\"ID\":7,\"Remarks\":[{\"Author\":\"late\"}]}",
}

func in() [][]byte {
	var out [][]byte
	for r := 0; r < 3; r++ {
		for _, d := range docs {
			out = append(out, []byte(d))
		}
	}
	return out
}

func describe(d *Doc) string {
	var b strings.Builder
	fmt.Fprintf(&b, "id=%d title=%q meta=%d remarks=%d[", d.ID, d.Title, len(d.Meta), len(d.Remarks))
	for _, r := range d.Remarks {
		s := "nil"
		if r.Score != nil {
			s = fmt.Sprint(*r.Score)
		}
		fmt.Fprintf(&b, "(%q,%q,%s)", r.Author, r.Text, s)
	}
	b.WriteString("]")
	return b.String()
}

// DecodeReader uses the record only through length, range and fields: its
// slice field keeps its backing array.
func DecodeReader(inputs [][]byte) string {
	var out []string
	for _, data := range inputs {
		var d Doc
		if err := json.Unmarshal(data, &d); err != nil {
			panic(err)
		}
		var b strings.Builder
		b.WriteString(fmt.Sprintf("id=%d title=%q meta=%d remarks=%d[", d.ID, d.Title, len(d.Meta), len(d.Remarks)))
		for i := range d.Remarks {
			s := "nil"
			if d.Remarks[i].Score != nil {
				s = fmt.Sprint(*d.Remarks[i].Score)
			}
			b.WriteString(fmt.Sprintf("(%q,%q,%s)", d.Remarks[i].Author, d.Remarks[i].Text, s))
		}
		b.WriteString("]")
		out = append(out, b.String())
	}
	return strings.Join(out, "\n")
}

// DecodeMarshal hands the slice field to json.Marshal, which tells nil from
// empty: the field must not be kept, the record still may be reused.
func DecodeMarshal(inputs [][]byte) string {
	var out []string
	for _, data := range inputs {
		d := &Doc{Title: "default"}
		if err := json.Unmarshal(data, d); err != nil {
			panic(err)
		}
		b, _ := json.Marshal(d.Remarks)
		out = append(out, fmt.Sprint(d.ID, d.Title, string(b)))
	}
	return strings.Join(out, "\n")
}

// DecodeNilCheck observes nil-ness of the slice field.
func DecodeNilCheck(inputs [][]byte) string {
	var out []string
	for _, data := range inputs {
		var d Doc
		if err := json.Unmarshal(data, &d); err != nil {
			panic(err)
		}
		out = append(out, fmt.Sprint(d.ID, d.Remarks == nil, len(d.Remarks)))
	}
	return strings.Join(out, " ")
}

// DecodeKeeps passes the record to a function that keeps it: not reusable.
var keptDocs []*Doc

func DecodeKeeps(inputs [][]byte) string {
	for _, data := range inputs {
		d := &Doc{}
		if err := json.Unmarshal(data, d); err != nil {
			panic(err)
		}
		keptDocs = append(keptDocs, d)
	}
	s := ""
	for _, d := range keptDocs[:4] {
		s += describe(d) + ";"
	}
	return s
}

func weighDoc(d *Doc) int {
	t := d.ID
	for i := range d.Remarks {
		t += len(d.Remarks[i].Author)*3 + len(d.Remarks[i].Text)
	}
	return t
}

// DecodeCallee passes the record to a function that only reads its slice
// field by index and length: the field may still be kept.
func DecodeCallee(inputs [][]byte) string {
	t := 0
	var out []string
	for _, data := range inputs {
		var d Doc
		if err := json.Unmarshal(data, &d); err != nil {
			panic(err)
		}
		t += weighDoc(&d)
		out = append(out, fmt.Sprint(t))
	}
	return strings.Join(out, " ")
}

func isNilRemarks(d *Doc) bool { return d.Remarks == nil }

// DecodeCalleeNil passes the record to a function that observes whether the
// slice field is nil: the field must not be kept, or a decode that leaves it
// unset would see an empty slice instead.
func DecodeCalleeNil(inputs [][]byte) string {
	var out []string
	for _, data := range inputs {
		var d Doc
		if err := json.Unmarshal(data, &d); err != nil {
			panic(err)
		}
		out = append(out, fmt.Sprint(isNilRemarks(&d)))
	}
	return strings.Join(out, " ")
}

var heldRemarks [][]Remark

func holdRemarks(d *Doc) { heldRemarks = append(heldRemarks, d.Remarks) }

// DecodeHolds passes the record to a function that keeps its slice field:
// the field must not be kept, or the held slices would be overwritten.
func DecodeHolds(inputs [][]byte) string {
	heldRemarks = nil
	for _, data := range inputs {
		var d Doc
		if err := json.Unmarshal(data, &d); err != nil {
			panic(err)
		}
		holdRemarks(&d)
	}
	s := ""
	for _, h := range heldRemarks[:8] {
		s += fmt.Sprint(len(h), ":")
		for _, r := range h {
			s += r.Author + "/" + r.Text + ","
		}
		s += ";"
	}
	return s
}

// InteriorIDs keeps a pointer into each record: reusing the record would
// make every kept pointer name the same storage.
func InteriorIDs(inputs [][]byte) string {
	var ids []*int
	for _, data := range inputs {
		d := &Doc{}
		if err := json.Unmarshal(data, d); err != nil {
			panic(err)
		}
		ids = append(ids, &d.ID)
	}
	s := ""
	for _, p := range ids[:5] {
		s += fmt.Sprint(*p, " ")
	}
	return s
}

type Node struct {
	Name  string
	Child *Remark
	Tags  []string
}

func fillNodes(ns []Node, round int) {
	for i := range ns {
		if (i+round)%2 == 0 {
			ns[i].Name = fmt.Sprint("n", round, "-", i)
			ns[i].Child = &Remark{Author: fmt.Sprint("c", i)}
		}
		if i%3 == 0 {
			ns[i].Tags = []string{"t"}
		}
	}
}

func summarise(ns []Node) string {
	names, kids, tags := 0, 0, 0
	for _, n := range ns {
		if n.Name != "" {
			names++
		}
		if n.Child != nil {
			kids++
		}
		tags += len(n.Tags)
	}
	return fmt.Sprint(len(ns), names, kids, tags)
}

// TypedSlices makes a slice of pointer-containing elements every iteration,
// growing, shrinking and empty.
func TypedSlices(sizes []int) string {
	var out []string
	for r, n := range sizes {
		ns := make([]Node, n)
		fillNodes(ns, r)
		out = append(out, summarise(ns))
	}
	return strings.Join(out, " ")
}

// TypedSliceCap observes the capacity of the made slice.
func TypedSliceCap(sizes []int) string {
	var out []string
	for _, n := range sizes {
		ns := make([]Node, n)
		out = append(out, fmt.Sprint(len(ns), cap(ns), ns == nil))
	}
	return strings.Join(out, " ")
}

// TypedSliceEmpty makes zero-length slices, which are non-nil.
func TypedSliceEmpty(sizes []int) string {
	var out []string
	for _, n := range sizes {
		ns := make([]Node, n)
		out = append(out, fmt.Sprint(len(ns), ns == nil))
	}
	return strings.Join(out, " ")
}

func tryNegative(n int) (msg string) {
	defer func() { msg = fmt.Sprint(recover()) }()
	for i := 0; i < 2; i++ {
		ns := make([]Node, n)
		_ = ns
	}
	return "ok"
}

type Leaf struct{ id int }

var finalized int

// HiddenReferences: a large first iteration writes children into the slice;
// later, smaller iterations must not keep those children reachable through
// the unused capacity of a reused backing array.
func HiddenReferences() string {
	finalized = 0
	type holder struct{ leaf *Leaf }
	sizes := []int{200, 3, 3, 3}
	seen := 0
	for r, n := range sizes {
		hs := make([]holder, n)
		for i := range hs {
			l := &Leaf{id: i}
			runtime.SetFinalizer(l, func(*Leaf) { finalized++ })
			hs[i].leaf = l
		}
		if r == 3 {
			for k := 0; k < 4; k++ {
				runtime.GC()
				runtime.Gosched()
			}
			seen = finalized
		}
		_ = hs
	}
	return fmt.Sprint("finalized-before-last-iteration-ends>=190:", seen >= 190)
}

// DecodeCount and SliceCount do nothing but the allocation under test, so
// the allocation counts compare the rewritten sites alone.
func DecodeCount(inputs [][]byte) int {
	n := 0
	for _, data := range inputs {
		var d Doc
		if err := json.Unmarshal(data, &d); err != nil {
			panic(err)
		}
		n += len(d.Remarks)
	}
	return n
}

func SliceCount(sizes []int) int {
	t := 0
	for _, n := range sizes {
		ns := make([]Node, n)
		for i := range ns {
			ns[i].Name = "x"
		}
		t += len(ns)
	}
	return t
}

func allocs() uint64 {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.Mallocs
}

func main() {
	inputs := in()
	fmt.Println("reader\n" + DecodeReader(inputs))
	fmt.Println("marshal\n" + DecodeMarshal(inputs))
	fmt.Println("nilcheck", DecodeNilCheck(inputs))
	fmt.Println("keeps", DecodeKeeps(inputs))
	fmt.Println("interior", InteriorIDs(inputs))
	fmt.Println("callee", DecodeCallee(inputs))
	fmt.Println("holds", DecodeHolds(inputs))
	fmt.Println("calleenil", DecodeCalleeNil(inputs))
	sizes := []int{0, 5, 2, 9, 0, 3, 3, 1, 7, 0}
	fmt.Println("slices", TypedSlices(sizes))
	fmt.Println("cap", TypedSliceCap(sizes))
	fmt.Println("empty", TypedSliceEmpty(sizes))
	fmt.Println("negative", tryNegative(-1), tryNegative(2))
	fmt.Println("hidden", HiddenReferences())

	many := make([][]byte, 2000)
	for i := range many {
		many[i] = []byte(docs[i%len(docs)])
	}
	many2 := make([]int, 2000)
	for i := range many2 {
		many2[i] = 1 + i%9
	}
	before := allocs()
	c1 := DecodeCount(many)
	mid := allocs()
	c2 := SliceCount(many2)
	after := allocs()
	fmt.Println("allocs decode", mid-before, "slices", after-mid, c1, c2)
}
`

func typedRewrite(t *testing.T, dir string, accept ...string) (*Result, *reclaim.Set) {
	t.Helper()
	return typedRewriteSeeded(t, dir, "", accept...)
}

func typedRewriteSeeded(t *testing.T, dir, seed string, accept ...string) (*Result, *reclaim.Set) {
	t.Helper()
	prog, err := load.Load(load.Options{Dir: dir, Patterns: []string{"."}})
	if err != nil {
		t.Fatal(err)
	}
	set := reclaim.Build(prog, "test")
	res, err := Transform(prog.Packages, Options{Typed: set, Plans: set, MaxRetain: 1 << 20, AcceptAssumptions: accept, TypedSeed: seed, assumeNoReentry: true})
	if err != nil {
		t.Fatal(err)
	}
	return res, set
}

func typedSite(res *Result, fn, shape string) *Site {
	for i := range res.Sites {
		if res.Sites[i].Kind == "typed_"+shape && res.Sites[i].Function == fn {
			return &res.Sites[i]
		}
	}
	return nil
}

func section(out, key string) string {
	lines := strings.Split(out, "\n")
	var b []string
	on := false
	for _, l := range lines {
		if on && (strings.HasPrefix(l, "marshal") || strings.HasPrefix(l, "nilcheck") || strings.HasPrefix(l, "keeps") || strings.HasPrefix(l, "interior") || strings.HasPrefix(l, "callee") || strings.HasPrefix(l, "holds") || strings.HasPrefix(l, "calleenil") || strings.HasPrefix(l, "slices") || strings.HasPrefix(l, "cap") || strings.HasPrefix(l, "empty") || strings.HasPrefix(l, "negative") || strings.HasPrefix(l, "hidden") || strings.HasPrefix(l, "allocs")) {
			break
		}
		if strings.HasPrefix(l, key) {
			on = true
		}
		if on {
			b = append(b, l)
		}
	}
	return strings.Join(b, "\n")
}

// Reusing the record and the typed slice changes where values live and
// nothing a program can observe: stale fields, stale elements, nil against
// empty, capacity and negative-length panics all match the original, and the
// allocations the rewrite removes are real.
func TestTypedReusePreservesBehaviour(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	dir := writeModule(t, typedProgram)
	original := runProgram(t, dir, "")
	if strings.Contains(original, "panic:") || !strings.Contains(original, "allocs decode") {
		t.Fatalf("the program itself failed:\n%s", original)
	}
	res, _ := typedRewrite(t, dir, "decoder_no_retain")
	for _, c := range []struct{ fn, shape string }{{"DecodeReader", "record"}, {"DecodeMarshal", "record"}, {"DecodeNilCheck", "record"}, {"TypedSlices", "slice"}, {"TypedSliceEmpty", "slice"}} {
		if s := typedSite(res, c.fn, c.shape); s == nil || !s.Transformed {
			t.Fatalf("%s must be transformed: %+v", c.fn, s)
		}
	}
	if s := typedSite(res, "DecodeReader", "record"); len(s.RetainedFields) != 1 || s.RetainedFields[0] != "Remarks" {
		t.Errorf("a slice field used by length, range and element access is kept: %+v", s.RetainedFields)
	}
	for _, fn := range []string{"DecodeMarshal", "DecodeNilCheck"} {
		if s := typedSite(res, fn, "record"); len(s.RetainedFields) != 0 {
			t.Errorf("%s observes the field's identity or nil-ness, so it must not be kept: %+v", fn, s.RetainedFields)
		}
	}
	if s := typedSite(res, "DecodeCallee", "record"); s == nil || !s.Transformed || len(s.RetainedFields) != 1 {
		t.Errorf("a callee that only reads the field by length and index keeps it: %+v", s)
	}
	if s := typedSite(res, "DecodeCalleeNil", "record"); s == nil || !s.Transformed || len(s.RetainedFields) != 0 {
		t.Errorf("a callee that observes nil-ness stops the field being kept: %+v", s)
	}
	if s := typedSite(res, "DecodeHolds", "record"); s == nil || len(s.RetainedFields) != 0 {
		t.Errorf("a callee that keeps the field must stop it being kept: %+v", s)
	}
	if s := typedSite(res, "DecodeKeeps", "record"); s == nil || s.Transformed {
		t.Errorf("a record that is stored must keep ordinary allocation: %+v", s)
	}
	if s := typedSite(res, "TypedSliceCap", "slice"); s == nil || !s.Transformed {
		t.Errorf("capacity of a made slice is preserved by a full slice expression, so cap() is not a blocker: %+v", s)
	}
	rewritten := runProgram(t, dir, overlayFor(t, res))
	for _, key := range []string{"reader", "marshal", "nilcheck", "keeps", "interior", "callee", "holds", "calleenil", "slices", "cap", "empty", "negative", "hidden"} {
		a, b := section(original, key), section(rewritten, key)
		if a == "" || a != b {
			t.Errorf("%s differs:\n  original:  %.600s\n  rewritten: %.600s", key, a, b)
		}
	}
	var d0, s0, d1, s1 uint64
	var c1, c2 int
	fmt.Sscanf(line(original, "allocs"), "allocs decode %d slices %d %d %d", &d0, &s0, &c1, &c2)
	var e1, e2 int
	fmt.Sscanf(line(rewritten, "allocs"), "allocs decode %d slices %d %d %d", &d1, &s1, &e1, &e2)
	if c1 == 0 || c1 != e1 || c2 != e2 {
		t.Errorf("results differ: %d %d vs %d %d", c1, c2, e1, e2)
	}
	if d0 == 0 || d1*100 > d0*85 || s0 < 1500 || s1*10 > s0 {
		t.Errorf("reuse must remove allocations: decode %d -> %d, slices %d -> %d", d0, d1, s0, s1)
	}
	t.Logf("allocations: decode %d -> %d, typed slices %d -> %d", d0, d1, s0, s1)
}

// Without the decoder assumption a decode loop keeps ordinary allocation;
// the assumption is reported on the site that relies on it.
func TestDecoderDestinationNeedsTheAssumption(t *testing.T) {
	t.Parallel()
	dir := writeModule(t, typedProgram)
	res, _ := typedRewrite(t, dir)
	s := typedSite(res, "DecodeReader", "record")
	if s == nil || s.Transformed || !strings.Contains(s.Reason, "decoder_no_retain") {
		t.Fatalf("an unaccepted assumption must stop the rewrite: %+v", s)
	}
	res, _ = typedRewrite(t, dir, "decoder_no_retain")
	if s := typedSite(res, "DecodeReader", "record"); s == nil || !s.Transformed || !strings.Contains(s.Assumption, "decoder") {
		t.Errorf("the assumption must be reported: %+v", s)
	}
}

// The generated code is ordinary typed Go: assignments of a typed value, a
// clear over the whole capacity, a full slice expression and no unsafe,
// reflect or runtime use.
func TestGeneratedTypedCodeIsOrdinaryGo(t *testing.T) {
	t.Parallel()
	dir := writeModule(t, typedProgram)
	res, _ := typedRewrite(t, dir, "decoder_no_retain")
	for _, src := range res.Files {
		text := string(src)
		for _, want := range []string{"clear(alloyKeep[:cap(alloyKeep)])", "alloyBuf[:alloyN:alloyN]", "clear(alloyBuf[:alloyUsed])", "alloyRec = Doc{}"} {
			if !strings.Contains(text, want) {
				t.Errorf("missing %q", want)
			}
		}
		generated := text[strings.Index(text, "func DecodeReader"):strings.Index(text, "// DecodeMarshal")]
		for _, bad := range []string{"unsafe", "reflect", "runtime."} {
			if strings.Contains(generated, bad) {
				t.Errorf("generated code must not use %s", bad)
			}
		}
	}
}

// Every seeded fault is a wrong typed rewrite; differential execution
// against the original program must expose each one, in the output a
// program of that shape would show. This is what makes a passing
// verification mean something.
func TestSeededTypedFaultsAreDetected(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	dir := writeModule(t, typedProgram)
	original := runProgram(t, dir, "")
	keys := []string{"reader", "marshal", "nilcheck", "keeps", "interior", "slices", "cap", "empty", "negative", "hidden"}
	detect := map[string][]string{
		SeedForceLifetime:  {"keeps", "interior"},
		SeedNoFieldClear:   {"reader"},
		SeedNoReset:        {"reader"},
		SeedNoBufferClear:  {"slices", "hidden"},
		SeedUncapped:       {"cap"},
		SeedKeepNilChecked: {"nilcheck"},
		SeedReuseEmpty:     {"empty"},
	}
	for seed, wantKeys := range detect {
		res, _ := typedRewriteSeeded(t, dir, seed, "decoder_no_retain")
		out := runProgram(t, dir, overlayFor(t, res))
		for _, key := range wantKeys {
			if section(original, key) == section(out, key) {
				t.Errorf("seed %s: %s output is unchanged, the fault went undetected", seed, key)
			}
		}
		// The seed must break something and the unseeded rewrite must not.
		var differs int
		for _, key := range keys {
			if section(original, key) != section(out, key) {
				differs++
			}
		}
		if differs == 0 {
			t.Errorf("seed %s: no output differs", seed)
		}
	}
}
