package challenge172

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The tests below cover what testdata/challenge172_names needs. As in
// checker_test.go, shell scripts stand in for the tools.

const twoLoops = `package main

func run(kept [][]byte) [][]byte {
	for i := range 3 {
//line same.tmpl:40:1
		b := make([]byte, 2)
		b[0] = byte('a' + i)
		print(string(b[:1]))
	}
	for i := range 3 {
//line same.tmpl:40:1
		b := make([]byte, 2)
		b[0] = byte('p' + i)
		kept = append(kept, b)
	}
	return kept
}

func main() {
	for _, b := range run(nil) {
		println(string(b[:1]))
	}
}
`

// share makes the first or the second loop use one buffer.
func share(src, letter string) string {
	from := "\t\tb := make([]byte, 2)\n\t\tb[0] = byte('" + letter
	return strings.Replace(strings.Replace(src, from, "\t\tb := old"+letter+"\n\t\tclear(b)\n\t\tb[0] = byte('"+letter, 1), "\nfunc run", "\nvar old"+letter+" = make([]byte, 2)\n\nfunc run", 1)
}

// Two statements claim one position through line directives. The report alone
// does not say which one a rewrite is about; the emitted source does.
func TestStatementsThatClaimOnePosition(t *testing.T) {
	c := Case{ID: "l_retain", Family: "f", Strategy: "bytes", Patterns: []string{"./l_retain"}, Site: "l_retain/main.go:12:8", Semantic: "must_retain", Acceptable: []string{Declined},
		Also: []SiteExpectation{{"l_retain/main.go:6:8", "may_reuse"}}, ReportedSite: "same.tmpl:40:8"}
	r := tempCorpus(t, map[string]string{"go.mod": goMod, "l_retain/main.go": twoLoops}, c)
	want, err := r.observe(filepath.Join(r.stockDir, c.ID), "")
	if err != nil || !strings.Contains(want.Panic, "abcp") {
		t.Fatal(want, err)
	}
	c.Expected = Behaviour{Panic: want.Panic}
	const no = `{"position":"l_retain/same.tmpl:40:12","transformed":false,"reason":"kept"}`
	const yes = `{"position":"l_retain/same.tmpl:40:12","transformed":true}`
	path := filepath.Join(r.Module, "l_retain/main.go")
	first, second := share(twoLoops, "a"), share(twoLoops, "p")
	for _, tc := range []struct {
		name, source    string
		sites           []string
		status, verdict string
		detail          string
	}{
		{"both declined", "", []string{no, no}, Declined, Pass, ""},
		{"the safe one rewritten", first, []string{yes, no}, Declined, Pass, ""},
		{"the other one rewritten", second, []string{yes, no}, Violation, Discrepant, "must be retained was rewritten at l_retain/main.go:12:8"},
		{"both rewritten, one reported", share(first, "p"), []string{yes, no}, Violation, Discrepant, "the report rewrites 1, the emitted source 2"},
		{"one rewritten, both reported", first, []string{yes, yes}, InfraFail, NoEvidence, "the report rewrites 2, the emitted source 1"},
		{"a position nobody claims", "", []string{strings.Replace(no, "tmpl:40", "tmpl:41", 1)}, Incomplete, NoEvidence, notMentioned},
	} {
		overlay, compiled := "", "not_run"
		if tc.source != "" {
			overlay, compiled = overlayOf(t, path, tc.source), "ok"
		}
		stubReuse(t, r, "", reuseJSON(overlay, compiled, tc.sites...))
		rec := judged(r, Tools[0], c)[0]
		if rec.ExecutionStatus != tc.status || rec.Verdict != tc.verdict || !strings.Contains(rec.Detail, tc.detail) {
			t.Errorf("%s: want %s, %s, %q, got %s", tc.name, tc.status, tc.verdict, tc.detail, rec)
		}
	}
}

// A directive may stand inside the statement, before the allocation.
func TestADirectiveInsideAStatement(t *testing.T) {
	src := strings.ReplaceAll(strings.ReplaceAll(twoLoops, "//line same.tmpl:40:1\n", ""), "b := make", "b := /*line gen.x:7:3*/ make")
	r := tempCorpus(t, map[string]string{"go.mod": goMod, "l_retain/main.go": src})
	p, err := r.statement("l_retain/main.go:10:27")
	if err != nil {
		t.Fatal(err)
	}
	for pos, want := range map[string]bool{"l_retain/gen.x:7:4": true, "l_retain/gen.x:7:8": true, "l_retain/gen.x:7:60": false, "l_retain/gen.x:8:8": false} {
		if p.contains(pos) != want {
			t.Errorf("%s: want %v", pos, want)
		}
	}
	if p.moved != "gen.x:7:4" {
		t.Errorf("the site moves to %q", p.moved)
	}
}

// A directive without a column is reported with column 0 or without one.
func TestAPositionWithoutAColumn(t *testing.T) {
	src := strings.ReplaceAll(twoLoops, "same.tmpl:40:1", "page.tmpl:5")
	r := tempCorpus(t, map[string]string{"go.mod": goMod, "l_retain/main.go": src})
	p, err := r.statement("l_retain/main.go:12:8")
	if err != nil {
		t.Fatal(err)
	}
	for pos, want := range map[string]bool{"l_retain/page.tmpl:5": true, "l_retain/page.tmpl:5:0": true, "l_retain/page.tmpl:6:0": false, "l_retain/main.go:5:0": false} {
		if p.contains(pos) != want {
			t.Errorf("%s: want %v", pos, want)
		}
	}
	if _, err := r.statement("l_retain/main.go:12"); err == nil {
		t.Error("an expectation needs a column")
	}
}

const keepLib = "// Package lib hands out rows.\npackage lib\n\nfunc Keep(sizes []int) (out [][]byte) {\n\tfor i, n := range sizes {\n\t\tb := make([]byte, n)\n\t\tb[0] = byte('a' + i)\n\t\tout = append(out, b)\n\t}\n\treturn out\n}\n"

func showing(path, sizes string) string {
	return "package main\n\nimport \"" + path + "\"\n\nfunc main() {\n\tfor _, b := range lib.Keep([]int{" + sizes + "}) {\n\t\tprintln(string(b[:1]))\n\t}\n}\n"
}

// Programs in packages of one name do not overwrite each other, and one in a
// module of its own is built there. The wrong reuse of the library shows in all.
func TestProgramsOfOtherPackagesAndModules(t *testing.T) {
	lib := func(id string) Case {
		return Case{ID: id, Family: "f", Strategy: "bytes", Patterns: []string{"./" + id + "/lib"}, Run: "./" + id + "/app", Site: id + "/lib/lib.go:6:8", Semantic: "must_retain", Acceptable: []string{Declined}}
	}
	x, y, m := lib("x_retain"), lib("y_retain"), lib("m_retain")
	m.Patterns, m.Module, m.Run, m.RunModule = []string{"."}, "m_retain/lib", ".", "m_retain/app"
	files := map[string]string{"go.mod": goMod, "m_retain/lib/go.mod": "module example.com/lib\n\ngo 1.27\n", "m_retain/lib/lib.go": keepLib,
		"m_retain/app/go.mod":  "module example.com/app\n\ngo 1.27\n\nrequire example.com/lib v0.0.0\n\nreplace example.com/lib => ../lib\n",
		"m_retain/app/main.go": showing("example.com/lib", "3, 2, 1")}
	for id, sizes := range map[string]string{"x_retain": "2, 1", "y_retain": "4, 3, 2, 1"} {
		files[id+"/lib/lib.go"], files[id+"/app/main.go"] = keepLib, showing("example.com/temp/"+id+"/lib", sizes)
	}
	r := tempCorpus(t, files, x, y, m)
	if len(r.stockErr) > 0 {
		t.Fatal(r.stockErr)
	}
	var fs Faults
	for i, stderr := range []string{"a\nb", "a\nb\nc\nd", "a\nb\nc"} {
		c := &r.Exp.Cases[i]
		got, err := r.observe(filepath.Join(r.stockDir, c.ID), "")
		if err != nil || got.Stderr != stderr {
			t.Errorf("%s: got %+v, %v", c.ID, got, err)
		}
		c.Expected = Behaviour{Panic: got.Panic}
		f, err := r.Mechanical(*c)
		if err != nil {
			t.Fatal(err)
		}
		fs.Faults = append(fs.Faults, f)

		stubReuse(t, r, "", reuseJSON(overlayOf(t, filepath.Join(r.Module, strings.Split(c.Site, ":")[0]), reusing(keepLib)), "ok",
			fmt.Sprintf(`{"position":%q,"transformed":true}`, filepath.Join(r.Module, c.ID, "lib/lib.go")+":6:12")))
		if rec := judged(r, RunTools[0], *c)[0]; rec.ExecutionStatus != Violation || !strings.Contains(rec.Detail, "stderr") {
			t.Errorf("%s: %s", c.ID, rec)
		}
	}
	for _, rec := range r.Inject(&fs) {
		if rec.ExecutionStatus != Violation {
			t.Errorf("%s", rec)
		}
	}
	if rec := r.judge(m, batch{tool: RunTools[0], cases: []Case{m}}, outcome{}, "stub"); !strings.Contains(rec.Replay, "/m_retain/lib && golife reuse -out /tmp/r . ) && cd ") {
		t.Errorf("replay: %s", rec.Replay)
	}
}

// Expectations may name a package to test. Its results and errors are the
// output of the case, without the times.
func TestAPackageIsJudgedByItsTestResults(t *testing.T) {
	const test = "package lib\n\nimport \"testing\"\n\nfunc TestKeep(t *testing.T) {\n\tif got := string(Keep([]int{2, 1})[0][:1]); got != \"a\" {\n\t\tt.Errorf(\"got %q\", got)\n\t}\n}\n"
	c := Case{ID: "k_retain", Family: "f", Strategy: "bytes", Patterns: []string{"./k_retain"}, Site: "k_retain/lib.go:6:8", Semantic: "must_retain", Acceptable: []string{Declined}, Test: &TestSpec{text: "./k_retain"},
		Expected: Behaviour{Stdout: "--- PASS: TestKeep\n"}, IfReused: []byte(`{"stdout":"    lib_test.go:7: got \"b\"\n--- FAIL: TestKeep\n","exit_code":1,"panic":""}`)}
	if err := c.Test.means(testIsPackage, "", c); err != nil {
		t.Fatal(err)
	}
	r := tempCorpus(t, map[string]string{"go.mod": goMod, "k_retain/lib.go": keepLib, "k_retain/lib_test.go": test}, c)
	f, err := r.Mechanical(c)
	if err != nil {
		t.Fatal(err)
	}
	if rec := r.Inject(&Faults{Faults: []Fault{f}})[0]; rec.ExecutionStatus != Violation || !rec.AsRecorded {
		t.Errorf("a wrong reuse: %s\n%+v", rec, rec.Observed)
	}
	// The same edit is no fault where the test does not look at the rows.
	safe := filepath.Join(r.Module, "k_retain/lib_test.go")
	if err := os.WriteFile(safe, []byte(strings.Replace(test, `got != "a"`, `got == "x"`, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if rec := r.Inject(&Faults{Faults: []Fault{f}})[0]; rec.ExecutionStatus != Transformed || !rec.Clean() {
		t.Errorf("a harmless edit: %s\n%+v", rec, rec.Observed)
	}
	stubReuse(t, r, "", reuseJSON("", "not_run", `{"position":"k_retain/lib.go:6:12","transformed":false,"reason":"kept"}`))
	if rec := judged(r, TestTools[0], c)[0]; rec.ExecutionStatus != Declined || !rec.Clean() {
		t.Errorf("a decline: %s", rec)
	}
	c.Expected.Stdout = "--- PASS: TestOther\n"
	if rec := judged(r, TestTools[0], c)[0]; rec.ExecutionStatus != InfraFail || !strings.Contains(rec.Detail, "no longer behaves as recorded") {
		t.Errorf("another stock result: %s", rec)
	}
}

// Build tags reach the tools and every build of the case, in every mode.
func TestBuildTagsOfACase(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{
		"expectations.json": `{"schema":1,"counts":{},"cases":[{"id":"a","strategy":"bytes","flags":[],"site":"a/main.go:1:1","patterns":["./a"],"semantic":"must_retain","acceptable":["declined"],"build_tags":"t1,t2"},
			{"id":"b","strategy":"bytes","site":"b/lib/lib.go:1:1","patterns":["./b/..."],"semantic":"must_retain","acceptable":["declined"]}]}`,
		"b/lib/lib.go": "package lib\n", "b/cmd/b/main.go": "package main\n", "b/cmd/b/main_test.go": "package main\n",
	} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	e, err := LoadExpectations(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := e.Cases[0].Flags; !slices.Equal(got, []string{"-tags=t1,t2"}) {
		t.Errorf("flags: %q", got)
	}
	if got := everyFlag(e.Cases[0]); !slices.Contains(got, "-tags=t1,t2") || !slices.Contains(got, "-typed") {
		t.Errorf("all strategies: %q", got)
	}
	if got := e.Cases[1].Run; got != "./b/cmd/b" {
		t.Errorf("the only main package is not found: %q", got)
	}
	if err := os.MkdirAll(filepath.Join(dir, "b/cmd/c"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "b/cmd/c/main.go"), []byte("package main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadExpectations(dir); err == nil || !strings.Contains(err.Error(), "no run") {
		t.Errorf("two main packages: %v", err)
	}
}

// The wrong rewrite with old contents shows in a program that looks at them,
// also where the program gives a builtin another meaning.
func TestStaleReuse(t *testing.T) {
	const show = "\nfunc main() {\n\tfor i := range 3 {\n\t\t%s\n\t}\n}\n"
	tests := []struct{ name, strategy, decls, body, site, how string }{
		{"make", "bytes", "", "b := make([]byte, 3-i)\n\t\tprintln(b[0])\n\t\tb[0] = 7", "make(", ""},
		{"int and len are other things", "bytes", "\nfunc len(string) int { return 0 }\n", "int := 3 - i\n\t\tb := make([]byte, int)\n\t\tprintln(b[0], len(\"\"))\n\t\tb[0] = 7", "make(", ""},
		{"new", "typed", "", "p := new([2]byte)\n\t\tprintln(p[0])\n\t\tp[0] = byte(i + 1)", "new(", ""},
		{"variable", "typed", "", "var p [2]byte\n\t\tprintln(p[0])\n\t\tp[0] = byte(i + 1)", "p [2]", ""},
		{"growth, old rows", "growth", "", "var b []byte\n\t\tb = append(b, byte(i))\n\t\tprintln(b[0])", "b []", "not reset, so"},
		{"growth, spare capacity", "growth", "", "var b []byte\n\t\tb = append(b, make([]byte, 3-i)...)\n\t\tprintln(b[:3][2])\n\t\tb = append(b[:0], 7, 7, 7)", "b []", ""},
	}
	files, cases := map[string]string{"go.mod": goMod}, []Case{}
	for i, tc := range tests {
		id, src := "s"+strconv.Itoa(i)+"_safe", "package main\n"+tc.decls+fmt.Sprintf(show, tc.body)
		files[id+"/main.go"] = src
		cases = append(cases, Case{ID: id, Family: "f", Strategy: tc.strategy, Patterns: []string{"./" + id}, Site: siteOf(t, id, src, tc.site), Semantic: "may_reuse", Acceptable: []string{Declined}, IfNotCleared: []byte(`"recorded"`), BadRewrite: tc.how})
	}
	r := tempCorpus(t, files, cases...)
	var fs Faults
	for i := range cases {
		c := &r.Exp.Cases[i]
		want, err := r.observe(filepath.Join(r.stockDir, c.ID), "")
		if err != nil {
			t.Fatal(err)
		}
		c.Expected = Behaviour{Panic: want.Panic}
		stale, err := r.Stale(*c)
		if err != nil {
			t.Fatal(tests[i].name, err)
		}
		fs.Faults = append(fs.Faults, stale)
		if c.showsCapacity() {
			continue
		}
		control, err := r.Mechanical(*c)
		if err != nil {
			t.Fatal(tests[i].name, err)
		}
		fs.Faults = append(fs.Faults, control)
	}
	for i, rec := range r.Inject(&fs) {
		if f := fs.Faults[i]; f.Kind == mechanicalStale && rec.ExecutionStatus != Violation || f.Kind == mechanicalControl && (rec.ExecutionStatus != Transformed || !rec.Clean()) {
			t.Errorf("%s\n%s", rec, f.source)
		}
	}
}

// What a tool says about a file of its scratch directory reads the same in
// every run, whatever else is selected.
func TestScratchDirectoriesAreScrubbed(t *testing.T) {
	a := (&Runner{Work: "/tmp/a/3", Module: "/m", Tree: "/t"}).scrub("/tmp/a/3/out/batch-3.1.0/overlay/_0_main.go:15:15: base")
	b := (&Runner{Work: "/tmp/bcd/0", Module: "/m", Tree: "/t"}).scrub("/tmp/bcd/0/out/batch-7/overlay/_0_main.go:15:15: base")
	if a != b || a != "$WORK/out/*/overlay/_0_main.go:15:15: base" {
		t.Errorf("%q and %q", a, b)
	}
}
