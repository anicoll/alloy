package decisions

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/analysis"
	"github.com/anicoll/alloy/internal/appendgen"
	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/ownership"
	"github.com/anicoll/alloy/internal/reclaim"
	"github.com/anicoll/alloy/internal/reuse"
)

// The growth rewrite replaces the appends x = append(x, ...) of one variable.
// Another append of the same buffer is not part of the operation.
func TestGrowthGroupIsOneVariable(t *testing.T) {
	const src = `package main

func n() int { return 3 }
func use(b []byte) int { return len(b) }
func f() {
	for range 3 {
		var a, k []byte
		for i := range n() {
			a = append(a, byte(i)) // grows a
			a = append(a, 1)
		}
		k = append(a, 7) // not a self append
		use(k)
	}
}
func main() { f() }
`
	dir := t.TempDir()
	for name, s := range map[string]string{"go.mod": "module example.com/m\n\ngo 1.24\n", "main.go": src} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	prog, err := load.Load(load.Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	ctx := analysis.Build(prog)
	recs, err := Build(Input{Ctx: ctx, Options: reuse.Options{Growth: true, Appends: appendgen.AnalyseWith(ctx, "test")}})
	if err != nil {
		t.Fatal(err)
	}
	line := func(text string) string {
		return fmt.Sprintf("main.go:%d:", 1+strings.Count(src[:strings.Index(src, text)], "\n"))
	}
	i := slices.IndexFunc(recs, func(r ownership.Record) bool { return strings.HasPrefix(r.SourcePosition, line("a = append(a, byte")) })
	if i < 0 {
		t.Fatalf("no record: %+v", recs)
	}
	var open, closed []string
	for _, o := range recs[i].Obligations {
		if o.Name == ownership.NoRetention && o.Status == ownership.Open {
			open = o.Evidence
		} else if o.Proof == "self_append" {
			closed = o.Evidence
		}
	}
	at := func(ev []string, text string) bool {
		return slices.ContainsFunc(ev, func(e string) bool { return strings.HasPrefix(e, line(text)) })
	}
	if !at(closed, "a = append(a, byte") || !at(closed, "a = append(a, 1)") || at(closed, "k = append") || !at(open, "k = append") {
		t.Errorf("self_append discharges %q, open %q", closed, open)
	}
}

// A typed site is joined to the allocation its statement makes, whatever else
// is allocated on the same line.
func TestJoinTypedStatement(t *testing.T) {
	const src = `package main

type child struct{ n int }
type rec struct {
	c  *child
	cs []*child
}

var kept []*child

func n() int { return 3 }
func f() {
	for range 3 {
		a := &rec{c: &child{n: 1}, cs: []*child{{n: 2}}}
		b := new(rec); c := make([]*child, n()); d := &rec{}
		var e rec
		p := &e
		kept = append(kept, a.c, b.c, c[0], d.c, p.c)
	}
}
func main() { f() }
`
	dir := t.TempDir()
	for name, s := range map[string]string{"go.mod": "module example.com/m\n\ngo 1.24\n", "main.go": src} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	prog, err := load.Load(load.Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	ctx := analysis.Build(prog)
	plans := reclaim.Build(prog, "test")
	res, err := reuse.Transform(prog.Packages, reuse.Options{Typed: plans})
	if err != nil {
		t.Fatal(err)
	}
	join, lines := NewJoiner(ctx), strings.Split(src, "\n")
	// The text that starts at the position the analyser gives the allocation.
	want := map[string]string{"a": "{c: &child", "b": "(rec); c", "c": "([]*child", "d": "{}"}
	for _, s := range res.Sites {
		text, ok := want[s.Var]
		if !ok {
			continue
		}
		delete(want, s.Var)
		ids := join.For(s)
		if len(ids) != 1 {
			t.Errorf("%s: joined to %v, want one allocation", s.Var, ids)
			continue
		}
		if at := lines[ids[0].Line-1][ids[0].Column-1:]; !strings.HasPrefix(at, text) {
			t.Errorf("%s: joined to the allocation at %q, want %q", s.Var, at, text)
		}
	}
	if len(want) > 0 {
		t.Errorf("the backend reports no site for %v", want)
	}
}
