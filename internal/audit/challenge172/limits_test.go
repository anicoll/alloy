package challenge172

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math/bits"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// The tests below cover what a run may leave out or tolerate: cases it takes
// apart, work that runs out of time, gaps, pins and entries on record. As in
// checker_test.go, shell scripts stand in for the tools.

// tempCorpus makes a challenge directory of its own with built stock programs.
func tempCorpus(t *testing.T, files map[string]string, cases ...Case) *Runner {
	t.Helper()
	if testing.Short() {
		t.Skip("builds and runs challenge programs")
	}
	dir, err := resolve(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for name, text := range files {
		path := filepath.Join(dir, name)
		if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, []byte(text), 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	work := t.TempDir()
	r := &Runner{Corpus: "temp", Module: dir, ModPath: "example.com/temp", Tree: dir, Revision: "stub", Work: work, Exp: &Expectations{Schema: 1, Cases: cases}, Workers: 1, Repeats: 1,
		ToolTimeout: time.Minute, RunTimeout: 20 * time.Second, stockDir: filepath.Join(work, "stock"), stockErr: map[string]string{}}
	r.buildStock(cases)
	return r
}

const goMod = "module example.com/temp\n\ngo 1.27\n"

// overlayOf writes an overlay that replaces one file.
func overlayOf(t *testing.T, path, text string) string {
	t.Helper()
	dir := t.TempDir()
	to, name := filepath.Join(dir, "to.go"), filepath.Join(dir, "overlay.json")
	data, err := json.Marshal(map[string]any{"Replace": map[string]string{path: to}})
	if err := errors.Join(err, os.WriteFile(to, []byte(text), 0o600), os.WriteFile(name, data, 0o600)); err != nil {
		t.Fatal(err)
	}
	return name
}

// A case with a module of its own is judged by go test: stock first, then the
// rewrite through both tools. It is in no build batch, and alloy build is not
// asked about it.
func TestModuleCasesRunGoTest(t *testing.T) {
	const main = "package main\n\nvar old []byte\n\nfunc put(n int) []byte {\n\td := make([]byte, n)\n\told = d\n\treturn d\n}\n\nfunc main() { put(1) }\n"
	const test = "package main\n\nimport \"testing\"\n\nfunc TestFresh(t *testing.T) {\n\ta := put(1)\n\ta[0] = 1\n\tif b := put(1); b[0] != 0 {\n\t\tt.Fatal(\"not fresh\")\n\t}\n}\n"
	c := Case{ID: "m_retain", Family: "slots", Strategy: "bytes", Patterns: []string{"./m_retain"}, Site: "m_retain/main.go:6:7", Semantic: "must_retain",
		Acceptable: []string{Declined}, Module: "m_retain", Test: &TestSpec{Command: []string{"go", "test", "-count=1", "."}}}
	r := tempCorpus(t, map[string]string{"go.mod": goMod, "m_retain/go.mod": "module example.com/temp/m\n\ngo 1.27\n", "m_retain/main.go": main, "m_retain/main_test.go": test}, c)
	if len(r.stockCases) != 0 || len(r.stockErr) != 0 {
		t.Errorf("the case went into the stock batch: %v %v", r.stockCases, r.stockErr)
	}
	reused := overlayOf(t, filepath.Join(r.Module, "m_retain/main.go"), strings.Replace(main, "\td := make([]byte, n)\n", "\td := old\n\tif cap(d) < n {\n\t\td = make([]byte, n)\n\t}\n", 1))
	const no = `{"position":"main.go:6:11","transformed":false,"reason":"kept"}`
	const yes = `{"position":"main.go:6:11","transformed":true}`
	declines := `{"tool":"alloy","patterns":["."],"summary":{"proposed":0,"declined":1,"files_changed":0},"sites":[` + strings.Replace(no, "transformed", "proposed", 1) + `],"files":[]}`
	alloy := func(test string) string {
		return "case $1 in\nanalyse) echo '" + declines + "';;\ntest) while [ \"$1\" != -- ]; do shift; done; shift\n" + test + ";;\n*) echo unexpected: \"$@\" >&2; exit 9;;\nesac\n"
	}
	run := func(golife, alloyTest string) []Record {
		stubReuse(t, r, "", golife)
		r.alloy = script(t, alloy(alloyTest))
		recs := r.Rewrites([]Case{c}, "stub", false, func(c Case) []string { return c.Flags })
		if len(recs) != 2 || recs[0].Tool != TestTools[0] || recs[1].Tool != TestTools[1] {
			t.Fatalf("want one record of each test tool, got %v", recs)
		}
		return recs
	}
	for _, rec := range run(reuseJSON("", "not_run", no), `exec go test "$@"`) {
		if rec.ExecutionStatus != Declined || !rec.Clean() {
			t.Errorf("a decline that passes the test: %s", rec)
		}
	}
	for _, rec := range run(reuseJSON(reused, "ok", yes), `exec go test -overlay=`+reused+` "$@"`) {
		if rec.ExecutionStatus != Violation || !strings.Contains(rec.Detail, "not fresh") || strings.Contains(rec.Detail, "0.0") {
			t.Errorf("a test that fails after the rewrite: %s", rec)
		}
	}
	if rec := run(reuseJSON("", "not_run", no), "exit 2")[1]; rec.ExecutionStatus != InfraFail || rec.Clean() {
		t.Errorf("alloy test that runs nothing: %s", rec)
	}
	if err := os.WriteFile(filepath.Join(r.Module, "m_retain/main_test.go"), []byte(strings.Replace(test, "!= 0", "== 0", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, rec := range run(reuseJSON("", "not_run", no), `exec go test "$@"`) {
		if rec.ExecutionStatus != InfraFail || !strings.Contains(rec.Detail, "stock go test does not pass") {
			t.Errorf("a stock test that fails: %s", rec)
		}
	}
}

// One bad case costs a few more runs, not one for each case, and a failure of
// the whole batch is kept even when the tool does not mention some sites.
func TestABadCaseIsIsolatedCheaply(t *testing.T) {
	var cases []Case
	for i := range 73 {
		id := fmt.Sprintf("p%02d_safe", i)
		cases = append(cases, Case{ID: id, Patterns: []string{"./" + id}})
	}
	// What golife prints for a program that does not load.
	echo := result{err: errors.New("exit status 1"), stderr: "golife reuse: load [" + strings.Join(patterns(cases), " ") + "]:\nexample.com/temp/p41_safe: /src/p41_safe/main.go:1:28: undefined: f\n"}.explain()
	for name, tc := range map[string]struct {
		msg  string
		most int
	}{
		"named after all patterns": {echo, 3},
		"named":                    {"no required module provides package temp/p41_safe; to add it", 3},
		"not named":                {"boom", 1 + 2*bits.Len(73)},
	} {
		runs, bad := 0, []string{}
		isolate(cases, func(cs []Case) string {
			runs++
			if !slices.ContainsFunc(cs, func(c Case) bool { return c.ID == "p41_safe" }) {
				return ""
			}
			if len(cs) == 1 {
				bad = append(bad, cs[0].ID)
			}
			return tc.msg
		})
		if runs > tc.most || !slices.Equal(bad, []string{"p41_safe"}) {
			t.Errorf("%s: %d runs, want at most %d; found %v", name, runs, tc.most, bad)
		}
	}

	r, cs := stubRunner(t, "calls_direct_safe", "calls_dup_safe", "calls_carried_retain", "cf_bounds_safe", "id_sameline_safe")
	log := filepath.Join(t.TempDir(), "log")
	stub := func(failIf string) []Record {
		_ = os.Remove(log)
		r.golife = script(t, "echo x >>"+log+"\ncase \"$*\" in\n"+failIf+") echo 'cannot load calls_carried_retain' >&2; exit 1;;\nesac\necho '"+reuseJSON("", "not_run")+"'\n")
		return judged(r, Tools[0], cs...)
	}
	recs := stub("*calls_carried_retain*")
	if n := strings.Count(read(t, log), "x"); n != 3 {
		t.Errorf("one bad case of five took %d runs, want 3", n)
	}
	if len(recs) != 5 {
		t.Fatalf("got %d records, want one for each case", len(recs))
	}
	for _, rec := range recs {
		if bad := strings.Contains(rec.Detail, "cannot load"); bad != (rec.Case == "calls_carried_retain") {
			t.Errorf("got %s", rec)
		}
	}
	recs = stub("*calls_direct_safe*calls_dup_safe*calls_carried_retain*")
	if len(recs) != 6 || recs[5].Kind != "batch" || recs[5].ExecutionStatus != InfraFail {
		t.Errorf("a failure of the batch alone is lost: %v", recs)
	}

	// A program that nothing can parse is one bad case, not a bad batch.
	bad := Case{ID: "bad_safe", Family: "f", Strategy: "bytes", Patterns: []string{"./bad_safe"}, Site: "bad_safe/main.go:9:9", Semantic: "may_reuse", Acceptable: []string{Declined}}
	good := bad
	good.ID, good.Patterns, good.Site = "good_safe", []string{"./good_safe"}, "good_safe/main.go:4:7"
	r = tempCorpus(t, map[string]string{"go.mod": goMod, "bad_safe/main.go": "package main\n\nfunc main() {\n", "good_safe/main.go": "package main\n\nfunc main() {\n\tb := make([]byte, 1)\n\t_ = b\n}\n"}, bad, good)
	if r.stockErr["bad_safe"] == "" || r.stockErr["good_safe"] != "" {
		t.Errorf("stock build: %v", r.stockErr)
	}
	r.golife = script(t, "case \"$*\" in\n*bad_safe*) echo 'bad_safe/main.go: syntax error' >&2; exit 1;;\nesac\necho '"+reuseJSON("", "not_run", `{"position":"good_safe/main.go:4:11","transformed":false,"reason":"x"}`)+"'\n")
	recs = judged(r, Tools[0], bad, good)
	if len(recs) != 2 || !strings.Contains(recs[0].Detail, "syntax error") || !recs[1].Clean() {
		t.Errorf("one program that does not parse: %v", recs)
	}
}

// A decline that another program of the batch caused is not the answer about the
// case: it is asked again alone, where a hidden rewrite shows.
func TestADeclineCausedByAnotherProgramIsAskedAgain(t *testing.T) {
	r, cs := stubRunner(t, "calls_carried_retain", "calls_direct_safe")
	c := cs[0]
	shared := `{"position":"calls_carried_retain/main.go:25:12","transformed":false,"reason":"slots: ` + wholeProgram + `"}`
	wrong := overlay(t, r, map[string]func(string) string{c.ID: replacing(t, "b := make([]byte, n)", "b := make([]byte, n, n+1)")})
	alone := strings.Replace(strings.Replace(shared, "false", "true", 1), wholeProgram, "x", 1)
	r.golife = script(t, "case \"$*\" in\n*calls_direct_safe*) echo '"+reuseJSON("", "not_run", shared, directNo)+"';;\n*) echo '"+reuseJSON(wrong, "ok", alone)+"';;\nesac\n")
	recs := judged(r, Tools[0], cs...)
	if len(recs) != 2 || recs[0].Case != c.ID || recs[0].Verdict != Discrepant || recs[1].ExecutionStatus != Declined {
		t.Errorf("got %v", recs)
	}
}

// Work that is not done at the deadline ends there and is incomplete: not a
// pass, not a broken tool, and not a program that hangs. It is announced.
func TestTheDeadlineLeavesIncompleteRecords(t *testing.T) {
	r, cs := stubRunner(t, "calls_direct_safe", "calls_dup_safe")
	soon := func() { r.Deadline = time.Now().Add(time.Second) }
	check := func(name string, began time.Time, recs []Record, want int) {
		t.Helper()
		if d := time.Since(began); d > 20*time.Second {
			t.Errorf("%s: took %v", name, d)
		}
		if len(recs) != want {
			t.Errorf("%s: %d records, want %d", name, len(recs), want)
		}
		for _, rec := range recs {
			if rec.ExecutionStatus != Incomplete || rec.Verdict != NoEvidence || !strings.Contains(rec.Detail, outOfTime) {
				t.Errorf("%s: %s", name, rec)
			}
		}
		if open := openRecords(recs); len(open) != 1 || !strings.Contains(open[0], fmt.Sprintf("INCOMPLETE: %d checks", want)) {
			t.Errorf("%s: announced as %q", name, open)
		}
	}
	own := func(Case) []string { return nil }

	r.golife, r.alloy = script(t, "sleep 60"), script(t, "sleep 60")
	soon()
	began := time.Now()
	check("both tools hang", began, r.Rewrites(cs, "stub", false, own), 4)
	check("nothing starts any more", began, r.Rewrites(cs, "stub", true, own), 4)
	check("native", began, r.Native([]NativeCheck{{Case: cs[0].ID, Plan: "reclaim", Want: "no_violation"}}), 1)
	check("plans", began, r.Plans([]PlanCheck{{Case: cs[0].ID, Site: cs[0].Site}}), 1)
	check("faults", began, r.Inject(&Faults{Faults: []Fault{{Case: cs[0].ID, Kind: "k", File: cs[0].ID + "/main.go"}}}), 1)

	r.Deadline = time.Time{}
	hang := overlay(t, r, map[string]func(string) string{cs[0].ID: replacing(t, "total := 0\n\tfor i", "total := 0\n\tfor len(sizes) > 0 {\n\t}\n\tfor i")})
	bin := filepath.Join(t.TempDir(), "hang")
	if res := run(r.Module, time.Minute, nil, "go", "build", "-overlay="+hang, "-o", bin, cs[0].Patterns[0]); res.err != nil {
		t.Fatal(res.explain())
	}
	soon()
	if status, detail, _ := r.compare(cs[0], bin); status != Incomplete || detail != outOfTime {
		t.Errorf("a run cut short is %s: %s", status, detail)
	}
}

// The deadline is that of the test process: a test with a runner of its own, or
// with none, starts no command after it either, and none outlives it.
func TestTheDeadlineCoversEveryTest(t *testing.T) {
	r, cs := stubRunner(t, "calls_direct_safe")
	stubReuse(t, r, "", reuseJSON("", "not_run", directNo))
	was := allWorkEnds
	defer func() { allWorkEnds = was }()
	allWorkEnds = time.Now().Add(time.Second)
	began := time.Now()
	if res := run(t.TempDir(), time.Minute, nil, "sleep", "30"); !res.timedOut || time.Since(began) > 15*time.Second {
		t.Errorf("a command that outlives the deadline: %+v after %v", res, time.Since(began))
	}
	if !r.Deadline.IsZero() {
		t.Fatal("this runner is to have no deadline of its own")
	}
	if res := run(t.TempDir(), time.Minute, nil, "true"); res.err == nil || res.err.Error() != outOfTime {
		t.Errorf("a command after the deadline: %+v", res)
	}
	if rec := judged(r, Tools[0], cs[0])[0]; rec.ExecutionStatus != Incomplete || rec.Clean() {
		t.Errorf("a check after the deadline: %s", rec)
	}
}

func TestTheDeadlineIsBeforeTheTestTimeout(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		full, env string
		timeout   time.Duration // 0: none
		want      time.Duration
	}{
		{"", "", 0, fastDeadline},
		{"", "", 20 * time.Minute, fastDeadline},
		{"", "", 5 * time.Minute, 270 * time.Second},
		{"", "3m", 20 * time.Minute, 3 * time.Minute},
		{"", "30m", 20 * time.Minute, 18 * time.Minute},
		{"1", "", 100 * time.Minute, 90 * time.Minute},
	} {
		t.Setenv("ALLOY_CHALLENGE_FULL", tc.full)
		t.Setenv("ALLOY_CHALLENGE_DEADLINE", tc.env)
		var end time.Time
		if tc.timeout > 0 {
			end = now.Add(tc.timeout)
		}
		if got, err := deadline(now, end); err != nil || got.Sub(now) != tc.want {
			t.Errorf("%+v: got %v, %v", tc, got.Sub(now), err)
		}
	}
	t.Setenv("ALLOY_CHALLENGE_DEADLINE", "soon")
	if _, err := deadline(now, now); err == nil {
		t.Error("a deadline that is no duration must be an error")
	}
}

// Every part of an expectation is pinned, and the program with it.
func TestPinsShowEveryWeakening(t *testing.T) {
	c := Case{ID: "a_retain", Family: "slots", Strategy: "bytes", Flags: []string{"-slots", "-max-retain=9"}, Patterns: []string{"./a_retain"}, Site: "a_retain/main.go:3:7", Semantic: "must_retain",
		Acceptable: []string{Declined}, Tags: []string{"run_alone"}, Expected: Behaviour{Stdout: "1\n"}, IfReused: json.RawMessage(`"2\n"`),
		Module: "a_retain", Test: &TestSpec{Command: []string{"go", "test", "."}}}
	dir := t.TempDir()
	write := func(name, text string) {
		path := filepath.Join(dir, name)
		if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, []byte(text), 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", goMod)
	write("a_retain/main.go", "package main\n")
	pins := func(c Case, fast string) []string {
		p, err := Pins(dir, &Expectations{Cases: []Case{c}}, nil, nil, Fast{filepath.Base(dir): {"a_retain": fast}})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	was := pins(c, "control")
	if d := PinChanges(was, pins(c, "control")); len(d) != 0 {
		t.Fatalf("no change gives %q", d)
	}
	for name, change := range map[string]func(*Case){
		"flags":              func(c *Case) { c.Flags = []string{"-slots"} },
		"tags":               func(c *Case) { c.Tags = nil },
		"site":               func(c *Case) { c.Site = "a_retain/main.go:4:7" },
		"semantic":           func(c *Case) { c.Semantic = "may_reuse" },
		"strategy":           func(c *Case) { c.Strategy = "slots" },
		"acceptable":         func(c *Case) { c.Acceptable = []string{Declined, Incomplete} },
		"positive control":   func(c *Case) { c.PositiveControl = true },
		"patterns":           func(c *Case) { c.Patterns = []string{"./..."} },
		"expected":           func(c *Case) { c.Expected.ExitCode = 2 },
		"if_reused":          func(c *Case) { c.IfReused = nil },
		"accept_unmentioned": func(c *Case) { c.AcceptUnmentioned = "why not" },
		"if_not_cleared":     func(c *Case) { c.IfNotCleared = json.RawMessage(`"3\n"`) },
		"bad_rewrite":        func(c *Case) { c.BadRewrite = "not reset" },
		"reported_site":      func(c *Case) { c.ReportedSite = "x.y:1:1" },
		"run":                func(c *Case) { c.Run = "./a_retain/app" },
		"run_module":         func(c *Case) { c.RunModule = "a_retain/app" },
		"module":             func(c *Case) { c.Module = "" },
		"test":               func(c *Case) { c.Test = &TestSpec{Command: []string{"go", "test", "-run=None", "."}} },
		"also":               func(c *Case) { c.Also = []SiteExpectation{{"a_retain/main.go:5:7", "may_reuse"}} },
	} {
		x := c
		change(&x)
		if len(PinChanges(was, pins(x, "control"))) == 0 {
			t.Errorf("a change of %s does not show", name)
		}
	}
	if len(PinChanges(was, pins(c, ""))) == 0 {
		t.Error("leaving the fast subset does not show")
	}
	if len(PinChanges(was, pins(c, "control"+golifeOnly))) == 0 {
		t.Error("one tool less in the fast subset does not show")
	}
	for _, f := range [][2]string{{"a_retain/main.go", "package main // changed\n"}, {"a_retain/lib/lib.go", "package lib\n"}, {"go.mod", goMod + "// changed\n"}} {
		before := pins(c, "control")
		write(f[0], f[1])
		if len(PinChanges(before, pins(c, "control"))) == 0 {
			t.Errorf("a change of %s does not show", f[0])
		}
	}
}

func TestAChallengeDirectoryNeedsExpectations(t *testing.T) {
	dir := t.TempDir()
	for _, d := range []string{"challenge172", "challenge172_next/x_safe", "other"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(d string) {
		if err := os.WriteFile(filepath.Join(dir, d, "expectations.json"), []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("challenge172")
	if _, err := Roots(dir); err == nil || !strings.Contains(err.Error(), "challenge172_next") {
		t.Errorf("a directory without expectations gives %v", err)
	}
	write("challenge172_next")
	if got, err := Roots(dir); err != nil || len(got) != 2 {
		t.Errorf("got %v, %v", got, err)
	}
}

// A recorded output of a wrong rewrite must be readable and differ from the
// expected one, and no key of a case may go unread.
func TestCaseFieldsAreChecked(t *testing.T) {
	const head = `{"schema":1,"test_is":"%s","cases":[{"id":"a","strategy":"bytes","site":"a/main.go:1:1","patterns":["./a"],"acceptable":["declined"],"expected":{"stdout":"1\n","exit_code":0,"panic":""},`
	for name, tc := range map[string]struct{ fields, want, testIs string }{
		"string":                {`"semantic":"must_retain","if_reused":"2\n"`, "", ""},
		"object":                {`"semantic":"must_retain","if_reused":{"stdout":"1\n","exit_code":2,"panic":"boom"}`, "", ""},
		"absent":                {`"semantic":"must_retain"`, "", ""},
		"same string":           {`"semantic":"must_retain","if_reused":"1\n"`, "is the expected output", ""},
		"same object":           {`"semantic":"must_retain","if_reused":{"stdout":"1\n","exit_code":0,"panic":""}`, "is the expected output", ""},
		"missing field":         {`"semantic":"must_retain","if_reused":{"stdout":"2\n"}`, "needs stdout", ""},
		"unknown field":         {`"semantic":"must_retain","if_reused":{"stdout":"2\n","exit_code":0,"panic":"","x":1}`, "unknown field", ""},
		"number":                {`"semantic":"must_retain","if_reused":2`, "if_reused", ""},
		"on a safe case":        {`"semantic":"may_reuse","if_reused":"2\n"`, "belongs to", ""},
		"not zeroed, same":      {`"semantic":"may_reuse","if_not_zeroed":"1\n"`, "is the expected output", ""},
		"a key nobody reads":    {`"semantic":"must_retain","modul":"a"`, "unknown field", ""},
		"module without a test": {`"semantic":"must_retain","module":"a"`, "need each other", ""},
		"not go test":           {`"semantic":"must_retain","module":"a","test":{"command":["true"]}`, "not go test", testIsCommand},
		"run":                   {`"semantic":"must_retain","run":"./a"`, "among the patterns", ""},
		"run below the case":    {`"semantic":"must_retain","run":"./a/cmd/x"`, "", ""},
		"not cleared, same":     {`"semantic":"may_reuse","if_not_cleared":"1\n"`, "is the expected output", ""},
		"another wrong rewrite": {`"semantic":"may_reuse","bad_rewrite":"capacity","if_reused":"2\n"`, "", ""},
		"tested package":        {`"semantic":"must_retain","test":"./a"`, "", testIsPackage},
		"another package":       {`"semantic":"must_retain","test":"./b"`, "not the package that is rewritten", testIsPackage},
		"run_module alone":      {`"semantic":"must_retain","run":"./a/x","run_module":"a/app"`, "needs run and module", ""},
		"run_module elsewhere":  {`"semantic":"must_retain","module":"a","run":".","run_module":"b"`, "not part of the case", ""},
		"run elsewhere":         {`"semantic":"must_retain","run":"./b"`, "the program of the case is ./a", ""},
		"named test":            {`"semantic":"must_retain","module":"a","test":"TestKeep"`, "", testIsName},
		"named test, no module": {`"semantic":"must_retain","test":"TestKeep"`, "need each other", testIsName},
		"not a test name":       {`"semantic":"must_retain","module":"a","test":"Keep|Drop"`, "not the name of a test", testIsName},
		"unknown key of a test": {`"semantic":"must_retain","module":"a","test":{"command":["go","test","."],"x":1}`, "unknown field", testIsCommand},
		"a test unexplained":    {`"semantic":"must_retain","module":"a","test":"TestKeep"`, "no test_is says", ""},
		"unknown meaning":       {`"semantic":"must_retain","module":"a","test":"TestKeep"`, "is no meaning", "regexp"},
		"meaning of nothing":    {`"semantic":"must_retain"`, "no case has a test", testIsName},
		"a name that is none":   {`"semantic":"must_retain","module":"a","test":"."`, "not the name of a test", testIsName},
		"a string, no command":  {`"semantic":"must_retain","module":"a","test":"."`, "does not fit the form", testIsCommand},
		"a command, no string":  {`"semantic":"must_retain","module":"a","test":{"command":["go","test","."]}`, "does not fit the form", testIsPackagePattern},
		"a pattern with output": {`"semantic":"must_retain","module":"a","test":"."`, "an empty expected output", testIsPackagePattern},
		"a name as a pattern":   {`"semantic":"must_retain","module":"a","test":"TestKeep"`, "is not a package pattern", testIsPackagePattern},
		"a name with a run":     {`"semantic":"must_retain","module":"a","run":".","test":"TestKeep"`, "excludes a run", testIsName},
		"a pattern without run": {`"semantic":"must_retain","module":"a","test":"TestKeep"`, "needs a run", testIsRunPattern},
		"an empty test":         {`"semantic":"must_retain","module":"a","test":""`, "the test is empty", testIsName},
		"stock test may fail":   {`"semantic":"must_retain","module":"a","test":{"command":["go","test","."],"exit_code":1}`, "must pass", testIsCommand},
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "expectations.json"), []byte(strings.Replace(head, "%s", tc.testIs, 1)+tc.fields+"}]}"), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := LoadExpectations(dir)
		if (err == nil) != (tc.want == "") || err != nil && !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: want %q, got %v", name, tc.want, err)
		}
	}
}

// A decline that alloy build makes with flags of its own is compared with the
// stock program made the same way. Flags that choose or change code do not
// excuse a difference.
func TestADeclineMayBeBuiltAnotherWay(t *testing.T) {
	r, cs := stubRunner(t, "calls_carried_retain")
	c := cs[0]
	const no = `{"position":"calls_carried_retain/main.go:25:12","proposed":false,"reason":"kept"}`
	kept := replacing(t, "b := make([]byte, n)", "b := make([]byte, n, n+1)")
	for _, tc := range []struct {
		name, flags string
		built       func(string) string
		own         []string // flags of the case
		status      string
	}{
		{"-trimpath", "-trimpath", nil, nil, Declined},
		{"-trimpath and a hidden rewrite", "-trimpath", kept, nil, Violation},
		{"other code", "-ldflags=-X=main.x=1 -gcflags=-N", nil, nil, Violation},
		{"-trimpath asked for by the case", "-trimpath", nil, []string{"-trimpath"}, Declined},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stubAlloy(t, r, c, no, nil, tc.built)
			r.alloy = script(t, strings.Replace(read(t, r.alloy), "exec go build ", "exec go build "+tc.flags+" ", 1))
			rec := r.batch(batch{Tools[1], tc.own, []Case{c}}, "stub", "stub")[0]
			if rec.ExecutionStatus != tc.status || rec.Clean() != (tc.status == Declined) {
				t.Errorf("want %s, got %s", tc.status, rec)
			}
		})
	}
	if tool, build := splitFlags([]string{"-slots", "-trimpath", "-tags=x"}); !slices.Equal(tool, []string{"-slots", "-tags=x"}) || !slices.Equal(build, []string{"-trimpath", "-tags=x"}) {
		t.Errorf("got %v, %v", tool, build)
	}
}

// Of two equal statements the rewritten one is found through the statements
// around it. Where nothing tells them apart the answer is incomplete, not the
// wrong one of the two.
func TestEqualStatements(t *testing.T) {
	src := func(first, second, between string) string {
		return "package main\n\nfunc use(b []byte) { println(len(b)) }\n\nfunc main() {\n\tvar b []byte\n\t" + first + "\n\t" + between + "\n\t" + second + "\n\tuse(b)\n}\n"
	}
	const old, new = "b = make([]byte, 8)", "b = make([]byte, 8, 9)"
	for _, tc := range []struct {
		name, first, second, between string
		lines                        string
	}{
		{"the first", new, old, "use(b)", "7"},
		{"the second", old, new, "use(b)", "9"},
		{"both", new, new, "use(b)", "7 9"},
		{"the first of two neighbours", new, old, "", "7? 9?"},
	} {
		got, err := changedStatements("x.go", []byte(src(old, old, tc.between)), []byte(src(tc.first, tc.second, tc.between)))
		if err != nil {
			t.Fatal(err)
		}
		var lines []string
		for _, s := range got {
			lines = append(lines, fmt.Sprint(s.line)+map[bool]string{true: "?"}[s.ambiguous])
		}
		if strings.Join(lines, " ") != tc.lines {
			t.Errorf("%s: got %v, want %s", tc.name, lines, tc.lines)
		}
	}

	c := Case{ID: "twins_safe", Family: "f", Strategy: "bytes", Patterns: []string{"./twins_safe"}, Site: "twins_safe/main.go:7:6", Semantic: "may_reuse", Acceptable: []string{Transformed, Declined}}
	c.Expected = Behaviour{Panic: "stderr: 8"}
	r := tempCorpus(t, map[string]string{"go.mod": goMod, "twins_safe/main.go": src(old, old, "")}, c)
	ov := overlayOf(t, filepath.Join(r.Module, "twins_safe/main.go"), src(new, old, ""))
	stubReuse(t, r, "", reuseJSON(ov, "ok", `{"position":"twins_safe/main.go:7:10","transformed":true}`))
	if rec := judged(r, Tools[0], c)[0]; rec.ExecutionStatus != Incomplete || rec.Clean() || !strings.Contains(rec.Detail, "equal statements") {
		t.Errorf("got %s", rec)
	}
}

// An entry on record that the run no longer shows is an error, whether the
// check now passes, fails in another way, or is gone.
func TestAnEntryThatEndedFails(t *testing.T) {
	k := Known{corpus: "c", Case: "x", Kind: "rewrite", Tools: []string{Tools[0]}, Flags: []string{"-slots"}, Status: Violation, Verdict: Discrepant, Detail: "d", Observed: json.RawMessage(`null`), Report: "B172-0"}
	rec := Record{Corpus: "c", Case: "x", Kind: "rewrite", Tool: Tools[0], Flags: []string{"-slots"}, ExecutionStatus: Violation, Verdict: Discrepant, Detail: "d"}
	fixed, other, late := rec, rec, rec
	fixed.ExecutionStatus, fixed.Verdict, fixed.Detail = Declined, Pass, ""
	other.Detail = "e"
	late.ExecutionStatus, late.Verdict, late.Detail = Incomplete, NoEvidence, outOfTime
	if n, err := k.Check([]Record{rec, rec}); n != 2 || err != nil {
		t.Errorf("the entry holds: got %d, %v", n, err)
	}
	for name, tc := range map[string]struct {
		recs []Record
		want string
	}{
		"fixed": {[]Record{fixed}, "correct or remove it"}, "fixed for one tool": {[]Record{rec, fixed}, "correct or remove it"}, "another difference": {[]Record{other}, "correct or remove it"},
		"gone": {nil, "no check"}, "out of time": {[]Record{late}, outOfTime},
	} {
		if _, err := k.Check(tc.recs); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

// A case may accept that its site is not mentioned. The record stays without
// evidence, and only the stock program is accepted.
func TestAnAcceptedGapIsNoEvidence(t *testing.T) {
	r, cs := stubRunner(t, "calls_carried_retain")
	c := cs[0]
	c.AcceptUnmentioned = "two allocations in one statement"
	stubReuse(t, r, "", reuseJSON("", "not_run"))
	rec := judged(r, Tools[0], c)[0]
	if rec.Accepted != c.AcceptUnmentioned || rec.ExecutionStatus != Incomplete || rec.Verdict != NoEvidence || rec.Clean() {
		t.Errorf("got %s", rec)
	}
	if n := Count([]Record{rec}, func(Record) string { return "" })[""]; n.Declined != 0 || n.Unmentioned != 1 || n.Incomplete != 1 {
		t.Errorf("counted as %+v", *n)
	}
	if open := openRecords([]Record{rec}); len(open) != 1 || !strings.HasPrefix(open[0], "NO EVIDENCE") {
		t.Errorf("announced as %q", open)
	}
	if rec := judged(r, Tools[0], cs[0])[0]; rec.Accepted != "" {
		t.Errorf("accepted without being asked: %s", rec)
	}
	stubAlloy(t, r, c, "", nil, replacing(t, "b := make([]byte, n)", "b := make([]byte, n, n+1)"))
	r.alloy = script(t, strings.Replace(read(t, r.alloy), `"declined":1`, `"declined":0`, 1))
	if rec := judged(r, Tools[1], c)[0]; rec.Accepted != "" || rec.ExecutionStatus != Violation {
		t.Errorf("a program that is not the stock program: %s", rec)
	}

	// The neighbour is rewritten, as its expectation allows, and the site is
	// not mentioned: this is not the stock program either.
	r, cs = stubRunner(t, "id_sameline_retain")
	c = cs[0]
	c.AcceptUnmentioned = "two allocations on one line"
	_, line, _, err := splitSite(c.Site)
	if err != nil {
		t.Fatal(err)
	}
	stubReuse(t, r, "", reuseJSON(overlay(t, r, map[string]func(string) string{c.ID: replacing(t, "a := make([]byte, n);", "a := make([]byte, n, n+3);")}), "ok",
		fmt.Sprintf(`{"position":"id_sameline_retain/main.go:%d:12","transformed":true}`, line)))
	if rec := judged(r, Tools[0], c)[0]; rec.Accepted != "" || rec.ExecutionStatus != Incomplete || rec.Detail != notMentioned {
		t.Errorf("a program with another rewrite: %s", rec)
	}
}

func TestTheFastSubsetHasItsParts(t *testing.T) {
	e := &Expectations{Cases: []Case{{ID: "pc", Family: "f", Semantic: "may_reuse", PositiveControl: true}, {ID: "p0", Family: "f", Semantic: "must_retain"}, {ID: "other", Family: "g", Semantic: "must_retain"}}}
	known := []Known{{Case: "p0"}}
	full := Fast{"c": {"pc": "control", "p0": "defect B172-0", "other": "family"}}
	if p := full.Problems("c", e, known); len(p) != 0 {
		t.Errorf("got %q", p)
	}
	for id, change := range map[string][2]string{"pc": {"", "positive control"}, "p0": {"family", "not listed as a defect"}, "other": {"", "want at least 1"}, "typo": {"family", "no case"}} {
		reason, want := change[0], change[1]
		f := Fast{"c": {"pc": "control", "p0": "defect B172-0", "other": "family"}}
		if f["c"][id] = reason; reason == "" {
			delete(f["c"], id)
		}
		if p := f.Problems("c", e, known); !strings.Contains(strings.Join(p, "\n"), want) {
			t.Errorf("%s as %q: want %q, got %q", id, reason, want, p)
		}
	}
}

// Of the programs that show one cause, two in each strategy and status do; one
// that says which cause it stands for cannot be exchanged for another.
func TestTheFastSubsetHoldsTwoOfEachCause(t *testing.T) {
	e, all := &Expectations{}, Fast{"c": {}}
	var known []Known
	add := func(strategy, report, status string, ids ...string) {
		for _, id := range ids {
			e.Cases = append(e.Cases, Case{ID: id, Strategy: strategy, Family: "f", Semantic: "must_retain"})
			known = append(known, Known{Case: id, Kind: "rewrite", Status: status, Report: "docs/" + report})
			all["c"][id] = "defect " + report
		}
	}
	add("bytes", "B172-1", Violation, "b1", "b2", "b3")
	add("bytes", "B172-1", InfraFail, "loud")
	add("typed", "B172-1", Violation, "t1")
	add("bytes", "B172-2", Violation, "x1", "x2")
	add("bytes", "B172-3", Incomplete, "gap")
	for _, tc := range []struct{ without, want string }{
		{"", ""}, {"b1", ""}, {"b3", ""}, {"gap", ""},
		{"b1 b2", "B172-1 bytes rewrite violation has 1 programs"}, {"loud", "infrastructure_failure has 0"}, {"t1", "B172-1 typed"}, {"x2", "B172-2 bytes"},
	} {
		f := Fast{"c": maps.Clone(all["c"])}
		for _, id := range strings.Fields(tc.without) {
			delete(f["c"], id)
		}
		if got := f.Problems("c", e, known); len(got) != min(1, len(tc.want)) || !strings.Contains(strings.Join(got, "\n"), tc.want) {
			t.Errorf("without %q: want %q, got %q", tc.without, tc.want, got)
		}
	}
}

// The slots strategy is switched off: a control and three defects of it do, in
// whatever directory. No other strategy is sampled.
func TestTheFastSubsetSamplesSlots(t *testing.T) {
	e := &Expectations{Cases: []Case{{ID: "c1", Strategy: "slots", Family: "f", Semantic: "may_reuse", PositiveControl: true},
		{ID: "d1", Strategy: "slots", Family: "f", Semantic: "must_retain"}, {ID: "d2", Strategy: "slots", Family: "f", Semantic: "must_retain"}}}
	known := []Known{{Case: "d1"}, {Case: "d2"}}
	if p := (Fast{"c": {}}).Problems("c", e, known); len(p) != 0 {
		t.Errorf("a directory of slots alone: %q", p)
	}
	exps := map[string]*Expectations{"c": e, "d": {Cases: []Case{{ID: "d3", Strategy: "slots"}, {ID: "b", Strategy: "bytes", PositiveControl: true}}}}
	sample := Fast{"c": {"c1": "control", "d1": "defect B172-1", "d2": "defect B172-2"}, "d": {"d3": "defect B172-3"}}
	if p := sample.SlotsSample(exps); len(p) != 0 {
		t.Errorf("a sample: %q", p)
	}
	sample["c"]["c1"], sample["d"]["b"], sample["d"]["d3"] = "", "control", "defect B172-2"
	if p := strings.Join(sample.SlotsSample(exps), "\n"); !strings.Contains(p, "no positive control") || !strings.Contains(p, "2 slots defects") {
		t.Errorf("no sample: %q", p)
	}
	for i := range e.Cases {
		e.Cases[i].Strategy = "bytes"
	}
	p := strings.Join((Fast{"c": {"d1": "defect B172-0"}}).Problems("c", e, known), "\n")
	if !strings.Contains(p, "c1 is a positive control") || !strings.Contains(p, "has 1 programs listed as a defect, want at least 2 of d1, d2") {
		t.Errorf("an enabled strategy: %q", p)
	}
}
