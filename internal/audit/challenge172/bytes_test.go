package challenge172

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

var byteRecords []Record

// The wide mode says how much of what the programs allocate is at the sites it
// checks. A program without a profile stays in the table as one.
func TestCoverageByBytes(t *testing.T) {
	cs := theCorpora(t)
	if !everyProgram() {
		t.Skip("the wide mode measures bytes")
	}
	for _, c := range cs {
		byteRecords = append(byteRecords, c.Bytes(c.cases)...)
	}
	recs := byteRecords
	if len(rewrites) > 0 {
		recs = append(recs[:len(recs):len(recs)], rewrites...)
	}
	n := 0
	for _, c := range cs {
		n += len(c.cases)
		for _, m := range unprofiled(c.cases, slices.DeleteFunc(slices.Clone(byteRecords), func(r Record) bool { return r.Corpus != c.Corpus })) {
			t.Errorf("%s/%s", c.Corpus, m)
		}
	}
	if n == 0 {
		t.Error("no program was measured")
	}
	t.Log("\n" + BytesTable(recs))
}

// unprofiled lists the programs that lack a profile and should have one. The go
// command writes none for the tests of several packages.
func unprofiled(cases []Case, recs []Record) []string {
	profiled, why := map[string]bool{}, map[string]string{}
	for _, r := range recs {
		profiled[r.Case], why[r.Case] = r.Clean(), r.Detail
	}
	var out []string
	for _, c := range cases {
		several := c.Test != nil && c.Run == "" && slices.ContainsFunc(c.Test.Command, func(a string) bool { return strings.HasSuffix(a, "...") })
		if profiled[c.ID] == several {
			out = append(out, fmt.Sprintf("%s: has a profile: %v, want %v: %s", c.ID, profiled[c.ID], !several, why[c.ID]))
		}
	}
	return out
}

func TestAMissingProfileIsNoticed(t *testing.T) {
	cases := []Case{{ID: "a"}, {ID: "b"}, {ID: "several", Test: &TestSpec{Command: []string{"go", "test", "./..."}}}}
	rec := func(id, verdict string) Record { return Record{Case: id, Verdict: verdict} }
	for _, tc := range []struct {
		recs []Record
		want int
	}{
		{[]Record{rec("a", Pass), rec("b", Pass), rec("several", NoEvidence)}, 0},
		{[]Record{rec("a", Pass), rec("b", NoEvidence), rec("several", NoEvidence)}, 1},
		{[]Record{rec("a", Pass), rec("several", NoEvidence)}, 1},
		{[]Record{rec("a", Pass), rec("b", Pass), rec("several", Pass)}, 1}, // the exception has ended
		{nil, 2},
	} {
		if got := unprofiled(cases, tc.recs); len(got) != tc.want {
			t.Errorf("%v: got %q, want %d", tc.recs, got, tc.want)
		}
	}
}

// bytesOf measures the program prog, whose files are given by their path in it.
func bytesOf(t *testing.T, files map[string]string, c Case) SiteBytes {
	t.Helper()
	dir := t.TempDir()
	files = maps.Clone(files)
	files["../go.mod"] = "module x\n\ngo 1.24\n"
	for name, text := range files {
		name = filepath.Join("prog", name)
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	c.ID = "prog"
	r := &Runner{Module: dir, ModPath: "x", Work: t.TempDir(), Workers: 1, ToolTimeout: toolTimeout, RunTimeout: toolTimeout}
	rec := r.Bytes([]Case{c})[0]
	got, ok := rec.Observed.(SiteBytes)
	if !ok || !rec.Clean() {
		t.Fatalf("no bytes: %s", rec)
	}
	return got
}

// Every byte goes to one part: the site, its line when that has several
// allocations, the rest of the program, or what is not matched.
func TestBytesAreAttributed(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	const src = `package main

import "strings"

var sink [][]byte

func main() {
	for range 8 {
		b := make([]byte, 1<<16)
		sink = append(sink, b)
	}
	c, d := make([]byte, 1<<14), make([]byte, 1<<15)
	sink = append(sink, c, d)
	var g []byte
	for range 2 {
		g = append(g, make([]byte, 1<<13)...)
	}
	sink = append(sink, g)
	sink = append(sink, []byte(strings.Repeat("x", 1<<17)))
	panic("the profile is written all the same")
}
`
	site := func(strategy, at string) SiteBytes {
		return bytesOf(t, map[string]string{"main.go": src}, Case{Strategy: strategy, Site: "prog/main.go:" + at})
	}
	b := site("bytes", "9:8")
	if b.Site != 8<<16 || b.Ambiguous != 0 || b.Program < 1<<14+1<<15+1<<17 || b.Unmatched < 1<<17 {
		t.Errorf("a site alone on its line: %+v", b)
	}
	two := site("bytes", "12:10")
	if two.Site != 0 || two.Ambiguous != 1<<14+1<<15 {
		t.Errorf("two allocations on one line: %+v", two)
	}
	// What is not matched differs a little between two runs of one program.
	if b.total()-b.Unmatched != two.total()-two.Unmatched {
		t.Errorf("the choice of the site changes what the program allocates: %+v, %+v", b, two)
	}
	if g := site("growth", "14:6"); g.Site != 0 || g.Ambiguous < 1<<13 {
		t.Errorf("a buffer that grows beside another allocation: %+v", g)
	}
}

// The base name and the line of a site do not name it: another package may have an
// allocation at the same ones, and line directives give them to another function
// or to another allocation of the same function.
func TestBytesOfANamesakeAreNotTheSites(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	work := func(pkg, size string) string {
		return "package " + pkg + "\n\nvar Sink []byte\n\nfunc Work() {\n\tSink = make([]byte, " + size + ")\n}\n"
	}
	packages := map[string]string{
		"main.go":        "package main\n\nimport (\n\t\"x/prog/a/work\"\n\tother \"x/prog/b/work\"\n)\n\nfunc main() { work.Work(); other.Work() }\n",
		"a/work/work.go": work("work", "1<<14"),
		"b/work/work.go": work("work", "1<<16"),
	}
	moved := map[string]string{}
	for name, text := range packages {
		moved[name] = strings.Replace(text, "\tSink =", "//line work.go:40:1\n\tSink =", 1)
	}
	directives := map[string]string{
		"main.go": `package main

var sink []byte

type list[T any] struct{ all [][]T }

func one() {
//line gen.y:9:1
	sink = make([]byte, 1<<14)
}

func (l *list[T]) two() {
	func() {
//line gen.y:9:1
		l.all = append(l.all, make([]T, 1<<16))
	}()
}

func three() {
	for range 2 {
//line gen.y:9:1
		sink = make([]byte, 1<<17)
	}
//line gen.y:9:1
	sink = make([]byte, 1<<18)
}

func main() {
	one()
	(&list[byte]{}).two()
	three()
	four()
}
`,
		"other.go": "package main\n\nfunc four() {\n//line gen.y:9:1\n\tsink = make([]byte, 1<<19)\n}\n",
	}
	for _, tc := range []struct {
		name      string
		files     map[string]string
		site      string
		at        int64
		ambiguous bool
	}{
		{"the first package", packages, "a/work/work.go:6:9", 1 << 14, false},
		{"the second package", packages, "b/work/work.go:6:9", 1 << 16, false},
		{"the first package, moved", moved, "a/work/work.go:7:9", 1 << 14, false},
		{"the second package, moved", moved, "b/work/work.go:7:9", 1 << 16, false},
		{"a function", directives, "main.go:9:9", 1 << 14, false},
		{"a closure in a generic method, beside an append", directives, "main.go:15:25", 1<<16 + 24, true},
		{"two of one function", directives, "main.go:22:10", 1<<18 + 1<<18, true},
		{"a function of another file", directives, "other.go:5:9", 1 << 19, false},
	} {
		b := bytesOf(t, tc.files, Case{Strategy: "bytes", Site: "prog/" + tc.site})
		got, other := b.Site, b.Ambiguous
		if tc.ambiguous {
			got, other = other, got
		}
		if got != tc.at || other != 0 || b.Program < 1<<14 {
			t.Errorf("%s: want %d bytes, ambiguous: %v, got %+v", tc.name, tc.at, tc.ambiguous, b)
		}
	}
}

func TestBytesTableKeepsWhatHasNoProfile(t *testing.T) {
	rec := func(kind, id, status, verdict string, seen any) Record {
		return Record{Kind: kind, Corpus: "c", Case: id, Strategy: "bytes", ExecutionStatus: status, Verdict: verdict, Observed: seen, Detail: map[bool]string{true: "no heap profile: x"}[verdict != Pass]}
	}
	table := BytesTable([]Record{
		rec("rewrite", "a", Transformed, Pass, nil), rec("rewrite", "b", Declined, Pass, nil), rec("rewrite", "d", Declined, Pass, nil),
		rec("bytes", "a", Unchanged, Pass, SiteBytes{10, 0, 20, 70}), rec("bytes", "b", Unchanged, Pass, SiteBytes{0, 50, 0, 50}), rec("bytes", "d", Incomplete, NoEvidence, nil),
	})
	for _, want := range []string{
		"| bytes | transformed | 1 | 1 | 100 | 10 (10.0%) | 0 (0.0%) | 20 (20.0%) | 70 (70.0%) |",
		"| bytes | declined | 2 | 1 | 100 | 0 (0.0%) | 50 (50.0%) | 0 (0.0%) | 50 (50.0%) |",
		"| bytes | all | 3 | 2 | 200 | 10 (5.0%) | 50 (25.0%) | 20 (10.0%) | 120 (60.0%) |",
		"1 programs without a profile: no heap profile: x",
	} {
		if !strings.Contains(table, want) {
			t.Errorf("want %q in\n%s", want, table)
		}
	}
}
