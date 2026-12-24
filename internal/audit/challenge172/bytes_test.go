package challenge172

import (
	"fmt"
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

func bytesOf(t *testing.T, id, src string, c Case) SiteBytes {
	t.Helper()
	dir := t.TempDir()
	for name, text := range map[string]string{"go.mod": "module x\n\ngo 1.24\n", id + "/main.go": src} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	c.ID = id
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
		return bytesOf(t, "prog", src, Case{Strategy: strategy, Site: "prog/main.go:" + at})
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
