package challenge172

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The tests below cover what testdata/challenge172_unsafe needs. As in
// checker_test.go, shell scripts stand in for the tools.

const (
	oddModule = "mods/a [x] $HOME"
	oddFile   = oddModule + "/work a.go"
	oddMain   = "package main\n\nimport \"fmt\"\n\nfunc main() { fmt.Println(string(Keep([]int{2, 1})[1][:1])) }\n"
	oddTest   = "package main\n\nimport \"testing\"\n\nfunc TestKeep(t *testing.T) {\n\tif got := string(Keep([]int{2, 1})[0][:1]); got != \"a\" {\n\t\tt.Fatalf(\"got %s, want a\", got)\n\t}\n}\n"
)

// oddCorpus is a challenge directory read from its files, with one module whose
// directory and file names need quoting. The program itself prints the right
// thing after a wrong reuse; its test does not. fields are those of the case.
func oddCorpus(t *testing.T, fields string) (*Runner, Case) {
	t.Helper()
	testIs := ""
	if strings.Contains(fields, `"test"`) {
		testIs = `"test_is":"run_pattern",`
	}
	files := map[string]string{"go.mod": goMod, oddFile: fmt.Sprintf(keepLoop, "main"), oddModule + "/main.go": oddMain, oddModule + "/keep [1]_test.go": oddTest,
		oddModule + "/go.mod":          "module example.com/odd\n\ngo 1.27\n\nrequire example.com/dep v0.0.0\n\nreplace example.com/dep => \"../dep b\"\n",
		oddModule + "/sub/sub.go":      "package sub\n\nimport _ \"example.com/dep\"\n",
		"mods/dep b/go.mod":            "module example.com/dep\n\ngo 1.27\n",
		"mods/dep b/dep.go":            "package dep\n",
		"mods/nobody/go.mod":           "module example.com/nobody\n\ngo 1.27\n",
		"expectations.json":            `{"schema":1,` + testIs + `"cases":[{"id":"u_retain","family":"f","strategy":"bytes","module":"` + oddModule + `","site":"` + oddFile + `:5:8","semantic":"must_retain","acceptable":["declined"],"expected":{"stdout":"b\n","exit_code":0,"panic":""},` + fields + `}]}`,
		"testdata/of/the/tool/ignored": "",
	}
	r := tempCorpus(t, files)
	e, err := LoadExpectations(r.Module)
	if err != nil {
		t.Fatal(err)
	}
	r.Exp = e
	r.buildStock(e.Cases)
	if len(r.stockErr) > 0 {
		t.Fatal(r.stockErr)
	}
	return r, e.Cases[0]
}

// oddTools answer about "work a.go" by its absolute path, as golife and alloy
// do for a name with a space. With a rewrite they share one buffer. alloy build
// and alloy test leave a line in the log.
func oddTools(t *testing.T, r *Runner, pattern string, rewritten bool) (log string) {
	t.Helper()
	path := filepath.Join(r.Module, oddFile)
	id := `"plan_id":"example.com/odd.Keep#alloc1@` + path + `:5:12","site_id":"example.com/odd.Keep#alloc1@` + path + `:5:12"`
	site := fmt.Sprintf(`{"position":"%s:5:12","%%s":%v,"reason":"kept",%s}`, path, rewritten, id)
	overlay, compiled, files, flag, n := "", "not_run", "[]", "", 0
	if rewritten {
		src := fmt.Sprintf(keepLoop, "main")
		overlay, compiled, n = overlayOf(t, path, reusing(src)), "ok", 1
		after := filepath.Join(t.TempDir(), "after.go")
		if err := os.WriteFile(after, []byte(reusing(src)), 0o600); err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal([]map[string]string{{"path": path, "diff": run(r.Work, testTimeout, nil, "diff", "-u", path, after).stdout}})
		if err != nil {
			t.Fatal(err)
		}
		files, flag = string(data), "-overlay="+overlay
	}
	log = filepath.Join(t.TempDir(), "log")
	report := fmt.Sprintf(`{"tool":"alloy","patterns":[%q],"summary":{"proposed":%d,"declined":%d,"files_changed":%d},"sites":[%s],"files":%s}`, pattern, n, 1-n, n, fmt.Sprintf(site, "proposed"), files)
	stubReuse(t, r, "", reuseJSON(overlay, compiled, fmt.Sprintf(site, "transformed")))
	r.alloy = script(t, "echo \"$*\" >>"+log+"\ncase $1 in\nanalyse) cat <<'END'\n"+report+"\nEND\n;;\nbuild) while [ \"$1\" != -o ]; do shift; done; exec go build "+flag+" \"$@\";;\ntest) while [ \"$1\" != -- ]; do shift; done; shift; exec go test "+flag+" \"$@\";;\nesac\n")
	return log
}

// With run and test, the program and the tests over the patterns must both be
// those of stock Go.
func TestAProgramWithATestBesideIt(t *testing.T) {
	r, c := oddCorpus(t, `"patterns":["./..."],"run":".","test":"TestKeep|TestNone","if_reused":"got b, want a"`)
	oddTools(t, r, "./...", false)
	recs := r.Rewrites([]Case{c}, "stub", false, eachOwn)
	if len(recs) != 2 || recs[0].Tool != TestTools[0] || recs[1].Tool != TestTools[1] {
		t.Fatalf("want one record of each test tool, got %v", recs)
	}
	for _, rec := range recs {
		if rec.ExecutionStatus != Declined || !rec.Clean() {
			t.Errorf("a decline: %s", rec)
		}
		if strings.Contains(rec.ToolSiteID, r.Module) || !strings.HasSuffix(rec.ToolSiteID, "@"+oddFile+":5:12") {
			t.Errorf("the identity %q is not relative", rec.ToolSiteID)
		}
		if rec.Allocation.Package != "example.com/odd" {
			t.Errorf("package %q", rec.Allocation.Package)
		}
		if !strings.Contains(rec.Replay, "/"+oddModule+"' && ") || !strings.Contains(rec.Replay, "'-run=TestKeep|TestNone' ./...") {
			t.Errorf("the replay command does not quote its words: %s", rec.Replay)
		}
	}
	oddTools(t, r, "./...", true)
	for _, rec := range r.Rewrites([]Case{c}, "stub", false, eachOwn) {
		if rec.ExecutionStatus != Violation || !strings.Contains(rec.Detail, "got b, want a") || !strings.Contains(rec.Detail, "must be retained was rewritten at "+oddFile) {
			t.Errorf("a reuse that the test shows: %s", rec)
		}
	}
	f, err := r.Mechanical(c)
	if err != nil {
		t.Fatal(err)
	}
	if rec := r.Inject(&Faults{Faults: []Fault{f}})[0]; rec.ExecutionStatus != Violation || !rec.AsRecorded {
		t.Errorf("the wrong reuse made by hand: %s", rec)
	}
	// The same edit where the test does not look: neither the helper package
	// nor anything else of the edit shows.
	quiet := filepath.Join(r.Module, oddModule, "keep [1]_test.go")
	if err := os.WriteFile(quiet, []byte(strings.Replace(oddTest, `!= "a"`, `== "x"`, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if rec := r.Inject(&Faults{Faults: []Fault{f}})[0]; rec.ExecutionStatus != Transformed || !rec.Clean() {
		t.Errorf("a harmless edit: %s", rec)
	}
	// Now only the program can show something.
	c.Expected.Stdout = "a\n"
	if rec := judged(r, TestTools[0], c)[0]; rec.ExecutionStatus != InfraFail || !strings.Contains(rec.Detail, "the program: stock Go no longer") {
		t.Errorf("a program that prints something else: %s", rec)
	}
	c.Test.Command[4] = "-run=TestNone"
	if rec := judged(r, TestTools[0], c)[0]; rec.ExecutionStatus != InfraFail || !strings.Contains(rec.Detail, "runs no test") {
		t.Errorf("a pattern that selects no test: %s", rec)
	}
}

// A program that is its own pattern is made by alloy build, as c.ID.
func TestAProgramInAModuleIsBuiltByAlloy(t *testing.T) {
	r, c := oddCorpus(t, `"patterns":["."],"run":"."`)
	r.Exp.Cases[0].Expected.Stdout, c.Expected.Stdout = "b\n", "b\n"
	for _, rewritten := range []bool{false, true} {
		log := oddTools(t, r, ".", rewritten)
		recs := r.Rewrites([]Case{c}, "stub", false, eachOwn)
		if len(recs) != 2 || recs[0].Tool != Tools[0] || recs[1].Tool != Tools[1] {
			t.Fatalf("want one record of each tool, got %v", recs)
		}
		if !strings.Contains(read(t, log), "\nbuild -optimise") {
			t.Errorf("alloy build did not run:\n%s", read(t, log))
		}
		for _, rec := range recs {
			// The program does not show this reuse; that the site was
			// rewritten is enough.
			if want := map[bool]string{false: Pass, true: Discrepant}[rewritten]; rec.Verdict != want {
				t.Errorf("rewritten %v: %s", rewritten, rec)
			}
		}
	}
}

// Pins follow a module to where it is, and to the modules it takes from beside
// it; one that belongs to nobody is found.
func TestModulesElsewhereArePinned(t *testing.T) {
	r, c := oddCorpus(t, `"patterns":["."],"run":"."`)
	pins := func() []string {
		p, err := Pins(r.Module, &Expectations{Cases: []Case{c}}, nil, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	for _, name := range []string{oddFile, oddModule + "/keep [1]_test.go", "mods/dep b/dep.go"} {
		was, path := pins(), filepath.Join(r.Module, name)
		if err := os.WriteFile(path, []byte(read(t, path)+"\n// changed\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if len(PinChanges(was, pins())) == 0 {
			t.Errorf("a change of %s does not show", name)
		}
	}
	if got, err := Strays(r.Module, r.Exp); err != nil || !slices.Equal(got, []string{"mods/nobody", "testdata"}) {
		t.Errorf("directories of no case: %q, %v", got, err)
	}
}

// A rewrite that is wrong only in a later run is found there: the stock test of
// that run is not the rewrite itself.
func TestALaterStockTestIsStillStock(t *testing.T) {
	const lib = "package lib\n\nimport \"runtime\"\n\nfunc Keep() string {\n\tb := make([]byte, 1)\n\tb[0] = 'a'\n\t_ = runtime.GOMAXPROCS(0)\n\treturn string(b)\n}\n"
	const test = "package lib\n\nimport (\n\t\"fmt\"\n\t\"testing\"\n)\n\nfunc TestKeep(t *testing.T) { fmt.Println(\"gx:\", Keep()) }\n"
	c := Case{ID: "k_retain", Family: "f", Strategy: "bytes", Patterns: []string{"."}, Site: "k_retain/lib.go:6:7", Semantic: "may_reuse", Acceptable: []string{Transformed},
		Module: "k_retain", Test: &TestSpec{text: "TestKeep"}, Expected: Behaviour{Stdout: "gx: a\n"}}
	if err := c.Test.means(testIsName, "", c); err != nil {
		t.Fatal(err)
	}
	r := tempCorpus(t, map[string]string{"go.mod": goMod, "k_retain/go.mod": "module example.com/temp/k\n\ngo 1.27\n", "k_retain/lib.go": lib, "k_retain/lib_test.go": test}, c)
	wrong := strings.Replace(strings.Replace(lib, "make([]byte, 1)", "make([]byte, 1, 2)", 1), "_ = runtime.GOMAXPROCS(0)", "if runtime.GOMAXPROCS(0) == 1 {\n\t\tb[0] = 'z'\n\t}", 1)
	stubReuse(t, r, "", reuseJSON(overlayOf(t, filepath.Join(r.Module, "k_retain/lib.go"), wrong), "ok", `{"position":"lib.go:6:11","transformed":true}`))
	t.Setenv("GOMAXPROCS", "4") // the first run takes it from here
	for repeats, want := range map[int]string{1: Transformed, 3: Violation} {
		r.Repeats = repeats
		if rec := judged(r, TestTools[0], c)[0]; rec.ExecutionStatus != want || want == Violation && !strings.Contains(rec.Detail, "gx: z") {
			t.Errorf("%d runs: want %s, got %s", repeats, want, rec)
		}
	}
}

// Only slots may be switched off. The reason at a site of another strategy is a
// failure, does not make the run one with disabled slots, and hides no entry.
func TestOnlySlotsMayBeDisabled(t *testing.T) {
	r, cs := stubRunner(t, "calls_carried_retain")
	const no = `{"position":"calls_carried_retain/main.go:25:12","transformed":false,"reason":"plan declines: strategy_disabled"}`
	stubReuse(t, r, "", reuseJSON("", "not_run", no))
	rec := judged(r, Tools[0], cs[0])[0]
	if rec.Verdict != Discrepant || !strings.Contains(rec.Detail, "only slots may be switched off, not bytes") {
		t.Errorf("got %s", rec)
	}
	if state, _ := SlotsState([]Record{rec}); state != "slots: not checked" {
		t.Errorf("the run is labelled %q", state)
	}
	rec.slotsOff = false // as read from a file
	if state, _ := SlotsState([]Record{rec}); state != "slots: not checked" {
		t.Errorf("the file is labelled %q", state)
	}
	entry := Known{corpus: r.Corpus, Case: rec.Case, Kind: "rewrite", Tools: []string{Tools[0]}, Flags: []string{""}, Status: Violation, Verdict: Discrepant, Detail: "d", Observed: json.RawMessage(`null`), Report: "B172-0"}
	if _, err := entry.Check([]Record{rec}); err == nil || errors.Is(err, errSwitchedOff) {
		t.Errorf("the entry is excused: %v", err)
	}
	// A slot elsewhere in the program is no excuse for an entry about bytes.
	pass := Record{Corpus: r.Corpus, Kind: "rewrite", Case: rec.Case, Tool: Tools[0], Flags: []string{}, Strategy: "bytes", slotsOff: true, ExecutionStatus: Declined, Verdict: Pass}
	if _, err := entry.Check([]Record{pass}); err == nil || errors.Is(err, errSwitchedOff) {
		t.Errorf("the entry is excused by a slot: %v", err)
	}
}

// A grown slice that takes another name does not change the temporary that is
// appended to it. Any other change of that statement does.
func TestARenamedGrownSlice(t *testing.T) {
	src := func(decl, statement string) []byte {
		return []byte("package main\n\nfunc main() {\n\t" + decl + "\n\t" + statement + "\n}\n")
	}
	before := src("var b []byte", "b = append(b, make([]byte, 4)...)")
	for _, tc := range []struct {
		statement string
		allocates bool
	}{
		{"k = append(k, make([]byte, 4)...)", false},
		{"k = append(k, make([]byte, 5)...)", true},
		{"k = append(k, old[:4]...)", true},
		{"k = append(b, make([]byte, 4)...)", true},
		{"k := append(k, make([]byte, 4)...)", true},
	} {
		got, err := changedStatements("x.go", before, src("k = k[:0]", tc.statement))
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 2 || got[1].allocates != tc.allocates {
			t.Errorf("%s: got %+v", tc.statement, got)
		}
	}
}

// The mechanical fault takes any length that make takes.
func TestMechanicalReuseTakesAnyLength(t *testing.T) {
	files, cases := map[string]string{"go.mod": goMod}, []Case{}
	for i, length := range []string{"'\\x03'", "3.0", "3+0i", "3.0<<(s&0)", "'\\x03'<<s>>s", "uint8(3)"} {
		id := fmt.Sprintf("m%d_retain", i)
		src := "package main\n\nimport \"fmt\"\n\nfunc main() {\n\tvar kept [][]byte\n\tfor i, s := range []uint{0, 1, 40} {\n\t\tb := make([]byte, " + length + ")\n\t\tb[0] = byte('a' + i)\n\t\tkept = append(kept, b)\n\t\t_ = s\n\t}\n\tfmt.Println(string(kept[0][0]), len(kept[0]), cap(kept[2]))\n}\n"
		files[id+"/main.go"] = src
		cases = append(cases, Case{ID: id, Family: "f", Strategy: "bytes", Patterns: []string{"./" + id}, Semantic: "must_retain", Acceptable: []string{Declined}, Site: siteOf(t, id, src, "make("),
			Expected: Behaviour{Stdout: "a 3 3\n"}, IfReused: json.RawMessage(`"c 3 3\n"`)})
	}
	r := tempCorpus(t, files, cases...)
	var fs Faults
	for _, c := range cases {
		f, err := r.Mechanical(c)
		if err != nil {
			t.Fatal(err)
		}
		fs.Faults = append(fs.Faults, f)
	}
	for i, rec := range r.Inject(&fs) {
		if rec.ExecutionStatus != Violation || !rec.AsRecorded {
			t.Errorf("%s\n%s", rec, fs.Faults[i].source)
		}
	}
}

// Some programs of the fast mode go through golife alone. What must go through
// both tools is checked.
func TestProgramsForGolifeOnly(t *testing.T) {
	own := func(id string) Case {
		return Case{ID: id, Family: "f", Strategy: "bytes", Semantic: "must_retain", Module: "mods/" + id, Test: &TestSpec{Command: []string{"go", "test", "."}}}
	}
	shared := Case{ID: "c", Strategy: "bytes", PositiveControl: true}
	f := Fast{"x": {"*": "golife only", "a": "defect B172-0" + golifeOnly, "b": "defect B172-0", "c": "control"}}
	exps := map[string]*Expectations{"x": {Cases: []Case{own("a"), own("b"), shared}}}
	if !f.OneTool("x", own("a")) || f.OneTool("x", own("b")) || !f.OneTool("x", shared) || f.OneTool("y", shared) {
		t.Error("the wrong programs go through one tool")
	}
	if got := f.BothTools(exps); len(got) != 5 || !slices.Contains(got, "a positive control of bytes") || slices.Contains(got, "a defect shown by a test") {
		t.Errorf("got %q", got)
	}
	delete(f["x"], "*")
	f["x"]["b"] += golifeOnly
	if got := f.BothTools(exps); len(got) != 5 || slices.Contains(got, "a positive control of bytes") || !slices.Contains(got, "a defect shown by a test") {
		t.Errorf("got %q", got)
	}
	if (Known{Tools: Tools}).alloyOnly() || !(Known{Tools: Tools[1:]}).alloyOnly() || (Known{Tools: TestTools[:1]}).alloyOnly() {
		t.Error("the wrong entries need alloy")
	}
	r := &Runner{Workers: 1, oneTool: map[string]bool{"a": true}, golife: "none", alloy: "none", Work: t.TempDir(), Module: t.TempDir()}
	count := map[string]int{}
	for _, rec := range r.Rewrites([]Case{own("a"), own("b")}, "stub", false, eachOwn) {
		count[rec.Case+" "+rec.Tool]++
	}
	if len(count) != 3 || count["a "+TestTools[1]] != 0 {
		t.Errorf("got %v", count)
	}
}

// Directories without a part are named in the merged table.
func TestMergedEvidenceNamesWhatIsMissing(t *testing.T) {
	dir := t.TempDir()
	at := func(name string) string { return filepath.Join(dir, name) }
	recs := []Record{{Schema: 1, Kind: "rewrite", Corpus: "challenge172", Revision: "sha", Case: "x", Strategy: "bytes", Tool: Tools[0], ExecutionStatus: Declined, Verdict: Pass}}
	if err := WriteEvidence(at("a.jsonl"), "sha", nil, recs, nil); err != nil {
		t.Fatal(err)
	}
	if err := MergeEvidence(at("all.jsonl"), []string{at("a.jsonl")}, map[string]int{"challenge172": 202, "challenge172_loops": 155}, openRecords); err != nil {
		t.Fatal(err)
	}
	table := read(t, TableFile(at("all.jsonl")))
	for _, want := range []string{"challenge172 1 of 202, challenge172_loops 0 of 155.", "- NOT CHECKED: no program of challenge172_loops is in this evidence\n"} {
		if !strings.Contains(table, want) {
			t.Errorf("no %q in\n%s", want, table)
		}
	}
}

// reported_site may be written from the challenge directory.
func TestAReportedSiteFromTheChallengeDirectory(t *testing.T) {
	r := tempCorpus(t, map[string]string{"go.mod": goMod, "l_retain/main.go": twoLoops})
	p, err := r.statement("l_retain/main.go:12:8")
	if err != nil {
		t.Fatal(err)
	}
	if !p.contains("l_retain/same.tmpl:40:8") || p.contains("other/same.tmpl:40:8") || p.moved != "same.tmpl:40:8" {
		t.Errorf("got %+v", p)
	}
	if !slices.Equal([]string{quote("a=b@c/x.go"), quote("it's [x]")}, []string{"a=b@c/x.go", `'it'\''s [x]'`}) {
		t.Error("quote")
	}
}

// The stock test of a case is run once for all tools, and again when a file of
// the case or the number of processors is another.
func TestTheStockTestIsShared(t *testing.T) {
	r, c := oddCorpus(t, `"patterns":["./..."],"run":".","test":"TestKeep"`)
	log := filepath.Join(t.TempDir(), "log")
	path := filepath.Join(r.Module, oddModule, "keep [1]_test.go")
	counted := strings.Replace(strings.Replace(oddTest, "import \"testing\"", "import (\n\t\"os\"\n\t\"testing\"\n)", 1), "\tif got", "\tf, _ := os.OpenFile(\""+log+"\", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)\n\t_, _ = f.WriteString(\"x\")\n\tif got", 1)
	runs := func(text string, want int) {
		t.Helper()
		if err := errors.Join(os.WriteFile(path, []byte(text), 0o600), os.WriteFile(log, nil, 0o600)); err != nil {
			t.Fatal(err)
		}
		oddTools(t, r, "./...", false)
		for _, rec := range r.Rewrites([]Case{c}, "stub", false, eachOwn) {
			if !rec.Clean() {
				t.Errorf("%s", rec)
			}
		}
		if n := len(read(t, log)); n != want {
			t.Errorf("the test ran %d times, want %d", n, want)
		}
	}
	runs(counted, 3) // stock, and the output of each tool
	runs(counted, 2)
	runs(counted+"\n// changed\n", 3)
	r.Repeats = 2
	runs(counted+"\n// changed\n", 5) // GOMAXPROCS=1 is new
}
