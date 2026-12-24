package challenge172

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

var faultRecords []Record

// Every hand-written wrong rewrite is a violation, and every program whose
// storage must be kept has one: a program that cannot show the fault would
// prove nothing about a tool that declines it.
func TestInjectedFaults(t *testing.T) {
	for _, c := range theCorpora(t) {
		t.Run(c.Corpus, func(t *testing.T) { injectFaults(t, c) })
	}
}

func injectFaults(t *testing.T, c *corpus) {
	fs, err := LoadFaults(c.dir)
	if err != nil {
		t.Fatal(err)
	}
	sel := Faults{Helper: fs.Helper}
	covered := map[string]bool{}
	for _, f := range fs.Faults {
		if c.selected(f.Case) {
			sel.Faults = append(sel.Faults, f)
			covered[f.Case] = covered[f.Case] || f.Kind == "missed_retention" || f.Kind == "wrong_instance"
		}
	}
	for _, x := range c.cases {
		switch {
		case covered[x.ID] || x.Semantic != "must_retain" && fs.byHand():
		case fs.byHand():
			t.Errorf("%s has no missed_retention fault", x.ID)
		case x.showsCapacity():
		case x.Semantic != "must_retain" && !everyProgram():
			// Neither program nor edit depends on the tools, and the wide mode
			// shows that the edit alone changes no safe program.
		default: // no hand-written fault in this directory
			f, err := c.Mechanical(x)
			if err != nil {
				t.Errorf("no evidence that %s can show a missed retention: %v", x.ID, err)
				continue
			}
			sel.Faults = append(sel.Faults, f)
		}
		if len(x.notCleared()) > 0 {
			f, err := c.Stale(x)
			if err != nil {
				t.Errorf("no evidence that %s can show old contents: %v", x.ID, err)
				continue
			}
			sel.Faults = append(sel.Faults, f)
		}
	}
	recs := c.Inject(&sel)
	faultRecords = append(faultRecords, recs...)
	caught, recorded, controls := map[string]int{}, 0, 0
	for i, rec := range recs {
		f := sel.Faults[i]
		t.Run(f.Case+"/"+f.Kind, func(t *testing.T) {
			why := handOnly[f.Case]
			switch p := faultProblem(rec); {
			case f.Kind == mechanicalStale && why != "" && rec.ExecutionStatus == Transformed && rec.Clean():
				t.Logf("NO EVIDENCE from this edit: %s", why)
			case p != "":
				t.Error(p)
			case f.Kind == mechanicalStale && why != "":
				t.Errorf("%s shows old contents after all: take it out of handOnly", f.Case)
			}
		})
		if rec.ExecutionStatus == Violation {
			caught[f.Strategy+"/"+f.Kind]++
		}
		if rec.AsRecorded {
			recorded++
		}
		if f.Kind == mechanicalControl {
			controls++
		}
	}
	t.Logf("faults caught by the output comparison: %v; %d show exactly the recorded wrong output; %d safe programs with the same edit", caught, recorded, controls)
}

// Hand-written faults may stand beside mechanical ones only where the file says so.
func TestFaultsSayWhoMakesTheOthers(t *testing.T) {
	for text, want := range map[string]string{
		`{"faults":[{}]}`:                       "by hand",
		`{"faults":[{}],"others":"mechanical"}`: "mechanical",
		`{"faults":[{}],"others":"none"}`:       "error",
		`{"others":"mechanical"}`:               "mechanical",
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "faults.json"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		fs, err := LoadFaults(dir)
		got := "error"
		if err == nil {
			got = map[bool]string{true: "by hand", false: "mechanical"}[fs.byHand()]
		}
		if got != want {
			t.Errorf("%s: got %s, %v", text, got, err)
		}
	}
}

// faultProblem says what is wrong with the result of an injected fault: the
// comparison must notice it, and must not notice the same edit in a program
// whose storage may be reused.
func faultProblem(rec Record) string {
	switch {
	case rec.Mode != mechanicalControl && rec.ExecutionStatus != Violation:
		return rec.Mode + " fault not reported: " + rec.String()
	case rec.Mode == mechanicalControl && !(rec.ExecutionStatus == Transformed && rec.Clean()):
		return "the mechanical reuse changes a safe program: " + rec.String()
	}
	return ""
}

// The tests below need no Alloy tool: shell scripts stand in for golife and
// alloy and misbehave in one way each.

var stubs struct {
	sync.Mutex
	dir string
	exp *Expectations
}

// stubRunner gives a runner on the main challenge directory whose stock
// programs are built and whose tools are the scripts the test writes.
func stubRunner(t *testing.T, ids ...string) (*Runner, []Case) {
	t.Helper()
	if testing.Short() {
		t.Skip("builds and runs challenge programs")
	}
	stubs.Lock()
	defer stubs.Unlock()
	if stubs.exp == nil {
		e, err := LoadExpectations(module())
		if err != nil {
			t.Fatal(err)
		}
		stubs.dir, stubs.exp = filepath.Join(workDir, "stubs"), e
	}
	mod, err := resolve(module())
	if err != nil {
		t.Fatal(err)
	}
	r := &Runner{Corpus: mainCorpus, Module: mod, ModPath: "example.com/challenge172", Tree: mod, Revision: "stub", Work: t.TempDir(), Exp: stubs.exp, Workers: 1, Repeats: 1,
		ToolTimeout: time.Minute, RunTimeout: 20 * time.Second, stockDir: stubs.dir, stockErr: map[string]string{}}
	var cases []Case
	for _, id := range ids {
		c := r.find(id)
		cases = append(cases, c)
		if _, err := os.Stat(filepath.Join(stubs.dir, id)); err != nil {
			r.buildStock([]Case{c})
		}
	}
	return r, cases
}

func script(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "tool")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// overlay writes the edited programs and an overlay file that names them.
func overlay(t *testing.T, r *Runner, edits map[string]func(string) string) string {
	t.Helper()
	dir := t.TempDir()
	replace := map[string]string{}
	for id, edit := range edits {
		path := filepath.Join(r.Module, id, "main.go")
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		replace[path] = filepath.Join(dir, id+".go")
		if err := os.WriteFile(replace[path], []byte(edit(string(src))), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	data, err := json.Marshal(map[string]any{"Replace": replace})
	if err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(dir, "overlay.json")
	if err := os.WriteFile(name, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return name
}

func replacing(t *testing.T, old, new string) func(string) string {
	return func(s string) string {
		t.Helper()
		if strings.Count(s, old) != 1 {
			t.Fatalf("%q occurs %d times", old, strings.Count(s, old))
		}
		return strings.Replace(s, old, new, 1)
	}
}

const (
	directYes = `{"position":"calls_direct_safe/main.go:24:12","transformed":true}`
	directNo  = `{"position":"calls_direct_safe/main.go:24:12","transformed":false,"reason":"none"}`
)

// reuseJSON is a well-formed golife reuse report.
func reuseJSON(overlay, compiled string, sites ...string) string {
	yes := strings.Count(strings.Join(sites, ""), `"transformed":true`)
	return fmt.Sprintf(`{"transformed":%d,"rejected":%d,"sites":[%s],"overlay":%q,"compiled":%q}`, yes, len(sites)-yes, strings.Join(sites, ","), overlay, compiled)
}

func stubReuse(t *testing.T, r *Runner, before, report string) {
	t.Helper()
	r.golife = script(t, before+"\ncat <<'END'\n"+report+"\nEND\n")
}

func judged(r *Runner, tool string, cases ...Case) []Record {
	return r.batch(batch{tool, nil, cases}, "stub", "stub")
}

// A tool that fails, hangs, does nothing or misreports is never clean.
func TestMisbehavingToolsAreNotClean(t *testing.T) {
	r, cs := stubRunner(t, "calls_direct_safe")
	c := cs[0]
	harmless := replacing(t, "b := make([]byte, n)", "b := make([]byte, n, n+1)")
	for _, tc := range []struct {
		name           string
		edit           func(string) string
		sites          []string
		compiled       string
		before         string
		report         string // in place of the well-formed one
		tool, run      time.Duration
		status, detail string
	}{
		{name: "control", edit: harmless, sites: []string{directYes}, compiled: "ok", status: Transformed},
		{name: "tool reports a build failure", edit: harmless, sites: []string{directYes}, compiled: "failed", status: InfraFail, detail: "does not build"},
		{name: "tool overlooks a build failure", edit: replacing(t, "b := make([]byte, n)", "b := undefined(n)"), sites: []string{directYes}, compiled: "ok", status: InfraFail, detail: "does not build"},
		{name: "verification incomplete", edit: harmless, sites: []string{directYes}, compiled: "incomplete", status: Incomplete},
		{name: "tool hangs", sites: []string{directYes}, compiled: "ok", before: "sleep 60", tool: testTimeout, status: Incomplete, detail: "timed out"},
		{name: "rewritten program hangs", edit: replacing(t, "total := 0\n\tfor i", "total := 0\n\tfor len(sizes) > 0 {\n\t}\n\tfor i"), sites: []string{directYes}, compiled: "ok", run: testTimeout, status: Violation, detail: "did not end"},
		{name: "rewritten program deadlocks", edit: replacing(t, "total := 0\n\tfor i", "total := 0\n\tselect {}\n\tfor i"), sites: []string{directYes}, compiled: "ok", status: Violation, detail: "deadlock"},
		{name: "rewritten program writes to stderr", edit: func(s string) string {
			return replacing(t, "\tfmt.Println(run(", "\tprintln(\"note\")\n\tfmt.Println(run(")(harmless(s))
		}, sites: []string{directYes}, compiled: "ok", status: Violation, detail: "stderr"},
		{name: "tool crashes", before: "echo boom >&2; exit 3", status: InfraFail, detail: "no usable report"},
		{name: "tool exits non-zero with a report", edit: harmless, sites: []string{directYes}, compiled: "ok", before: "trap 'exit 1' EXIT", status: InfraFail},
		{name: "nothing transformed", sites: []string{directNo}, compiled: "not_run", status: Declined, detail: "positive control"},
		{name: "site not reported", compiled: "not_run", status: Incomplete, detail: "not mention"},
		{name: "claimed but not emitted", sites: []string{directYes}, compiled: "ok", status: InfraFail, detail: "disagree"},
		{name: "emitted but not reported", edit: harmless, sites: []string{directNo}, compiled: "ok", status: InfraFail, detail: "disagree"},
		{name: "only a comment changed", edit: replacing(t, "b := make([]byte, n)", "b := make([]byte, n) // reused"), sites: []string{directYes}, compiled: "ok", status: InfraFail, detail: "statement is unchanged"},
		{name: "another statement changed", edit: replacing(t, "return total\n", "total += 0\n\treturn total\n"), sites: []string{directYes}, compiled: "ok", status: InfraFail, detail: "statement is unchanged"},
		{name: "changed output", edit: replacing(t, "return total\n", "return total + 1\n"), sites: []string{directYes}, compiled: "ok", status: Violation, detail: "stdout"},
		{name: "empty report", report: "{}", status: InfraFail, detail: "empty"},
		{name: "null report", report: "null", status: InfraFail, detail: "empty"},
		{name: "truncated report", report: `{"transformed":0,"rejected":1,"sites":[`, status: InfraFail, detail: "no usable report"},
		{name: "report about another program", report: reuseJSON("", "not_run", `{"position":"calls_dup_safe/main.go:30:12","transformed":false,"reason":"none"}`), status: InfraFail, detail: "not in"},
		{name: "renamed site list", report: `{"transformed":0,"rejected":1,"allocations":[` + directNo + `],"compiled":"not_run"}`, status: InfraFail, detail: "counts"},
		{name: "renamed decision", report: `{"transformed":0,"rejected":1,"sites":[{"position":"calls_direct_safe/main.go:24:12","rewritten":true,"reason":"x"}],"compiled":"not_run"}`, status: InfraFail, detail: "no decision"},
		{name: "renamed position", report: `{"transformed":0,"rejected":1,"sites":[{"pos":"calls_direct_safe/main.go:24:12","transformed":false,"reason":"x"}],"compiled":"not_run"}`, status: InfraFail, detail: "file:line:col"},
		{name: "renamed totals", report: `{"sites":[` + directNo + `],"compiled":"not_run"}`, status: InfraFail, detail: "counts"},
		{name: "renamed build result", report: `{"transformed":0,"rejected":1,"sites":[` + directNo + `]}`, status: InfraFail, detail: "compiled"},
		{name: "decline without a reason", report: reuseJSON("", "not_run", `{"position":"calls_direct_safe/main.go:24:12","transformed":false}`), status: InfraFail, detail: "without a reason"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r.ToolTimeout, r.RunTimeout = time.Minute, 20*time.Second
			if tc.report == "" {
				name := ""
				if tc.edit != nil {
					name = overlay(t, r, map[string]func(string) string{c.ID: tc.edit})
				}
				tc.report = reuseJSON(name, tc.compiled, tc.sites...)
			}
			stubReuse(t, r, tc.before, tc.report)
			if tc.tool > 0 {
				r.ToolTimeout = tc.tool
			}
			if tc.run > 0 {
				r.RunTimeout = tc.run
			}
			rec := judged(r, Tools[0], c)[0]
			if rec.ExecutionStatus != tc.status || !strings.Contains(rec.Detail, tc.detail) {
				t.Errorf("want %s (%s), got %s", tc.status, tc.detail, rec)
			}
			if rec.Clean() != (tc.name == "control") {
				t.Errorf("clean = %v: %s", rec.Clean(), rec)
			}
		})
	}
}

// Text on stderr before an unchanged panic line is a difference.
func TestStderrBeforeAPanicIsCompared(t *testing.T) {
	r, cs := stubRunner(t, "cf_bounds_safe")
	const yes = `{"position":"cf_bounds_safe/main.go:23:12","transformed":true}`
	same := replacing(t, "b := make([]byte, n)", "b := make([]byte, n, n+1)")
	stubReuse(t, r, "", reuseJSON(overlay(t, r, map[string]func(string) string{cs[0].ID: same}), "ok", yes))
	if rec := judged(r, Tools[0], cs[0])[0]; !rec.Clean() {
		t.Errorf("control: %s", rec)
	}
	noisy := func(s string) string {
		return replacing(t, "\t\ttotal += int(b[34])", "\t\tif n < 34 {\n\t\t\tprintln(\"note\")\n\t\t}\n\t\ttotal += int(b[34])")(same(s))
	}
	stubReuse(t, r, "", reuseJSON(overlay(t, r, map[string]func(string) string{cs[0].ID: noisy}), "ok", yes))
	if rec := judged(r, Tools[0], cs[0])[0]; rec.ExecutionStatus != Violation || !strings.Contains(rec.Detail, "note") {
		t.Errorf("got %s", rec)
	}
}

// A site the tool never mentions is not a decline, also where declining is
// what the program asks for.
func TestSilenceIsNotADecline(t *testing.T) {
	r, cs := stubRunner(t, "calls_carried_retain")
	stubReuse(t, r, "", reuseJSON("", "not_run"))
	if rec := judged(r, Tools[0], cs[0])[0]; rec.ExecutionStatus != Incomplete || rec.Clean() {
		t.Errorf("got %s", rec)
	}
	stubReuse(t, r, "", reuseJSON("", "not_run", `{"position":"calls_carried_retain/main.go:25:12","transformed":false,"reason":"kept"}`))
	if rec := judged(r, Tools[0], cs[0])[0]; rec.ExecutionStatus != Declined || !rec.Clean() {
		t.Errorf("a named decline is a pass, got %s", rec)
	}
}

// Transformed means that the statement of the site changed. A rewrite that the
// report or the expectations do not name is never clean.
func TestRewritesAreHeldAgainstTheSyntax(t *testing.T) {
	r, cs := stubRunner(t, "id_sameline_retain", "id_sameline_safe")
	const line = "a := make([]byte, n); b := make([]byte, n+1)"
	site := func(c Case, column int, yes bool) string {
		_, l, _, _ := splitSite(c.Site)
		return fmt.Sprintf(`{"position":"%s/main.go:%d:%d","transformed":%v,"reason":"x"}`, c.ID, l, column, yes)
	}
	for _, tc := range []struct {
		name            string
		c               Case
		new             string
		aYes, bYes      bool
		status, verdict string
		detail          string
	}{
		{"both rewritten and named", cs[1], "a := make([]byte, n, n+3); b := make([]byte, n+1, n+3)", true, true, Transformed, Pass, ""},
		{"only a is rewritten, both are named", cs[1], "a := make([]byte, n, n+3); b := make([]byte, n+1)", true, true, InfraFail, NoEvidence, "statement is unchanged"},
		{"both are rewritten, only b is named", cs[1], "a := make([]byte, n, n+3); b := make([]byte, n+1, n+3)", false, true, InfraFail, NoEvidence, "does not say so"},
		{"the allowed neighbour of a retained site", cs[0], "a := make([]byte, n, n+3); b := make([]byte, n+1)", true, false, Declined, Pass, ""},
		{"the retained site, reported as declined", cs[0], "a := make([]byte, n, n+3); b := make([]byte, n+1, n+3)", true, false, Declined, Discrepant, "must be retained"},
		{"the retained site, reported", cs[0], "a := make([]byte, n); b := make([]byte, n+1, n+3)", false, true, Transformed, Discrepant, "must be retained"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			name := overlay(t, r, map[string]func(string) string{tc.c.ID: replacing(t, line, tc.new)})
			stubReuse(t, r, "", reuseJSON(name, "ok", site(tc.c, 12, tc.aYes), site(tc.c, 34, tc.bYes)))
			rec := judged(r, Tools[0], tc.c)[0]
			if rec.ExecutionStatus != tc.status || rec.Verdict != tc.verdict || !strings.Contains(rec.Detail, tc.detail) {
				t.Errorf("want %s, %s (%s), got %s", tc.status, tc.verdict, tc.detail, rec)
			}
			if rec.EmittedDiff == "" {
				t.Error("the record holds no diff")
			}
		})
	}
	t.Run("a site without expectation", func(t *testing.T) {
		c := cs[0]
		c.Also = nil
		name := overlay(t, r, map[string]func(string) string{c.ID: replacing(t, line, "a := make([]byte, n, n+3); b := make([]byte, n+1)")})
		stubReuse(t, r, "", reuseJSON(name, "ok", site(c, 12, true), site(c, 34, false)))
		if rec := judged(r, Tools[0], c)[0]; rec.Clean() || !strings.Contains(rec.Detail, "no expectation") {
			t.Errorf("got %s", rec)
		}
	})
}

// stubAlloy answers analyse with a report on the edit shown, and build with a
// program made from the edit built.
func stubAlloy(t *testing.T, r *Runner, c Case, site string, shown, built func(string) string) {
	t.Helper()
	files, changed := "", 0
	if shown != nil {
		var ov struct{ Replace map[string]string }
		data, err := os.ReadFile(overlay(t, r, map[string]func(string) string{c.ID: shown}))
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(data, &ov); err != nil {
			t.Fatal(err)
		}
		for from, to := range ov.Replace {
			diff, err := json.Marshal(run(r.Work, time.Minute, nil, "diff", "-u", from, to).stdout)
			if err != nil {
				t.Fatal(err)
			}
			files, changed = fmt.Sprintf(`{"path":%q,"diff":%s}`, from, diff), 1
		}
	}
	yes := strings.Count(site, `"proposed":true`)
	report := fmt.Sprintf(`{"tool":"alloy","patterns":[%q],"summary":{"proposed":%d,"declined":%d,"files_changed":%d},"sites":[%s],"files":[%s]}`, c.Patterns[0], yes, 1-yes, changed, site, files)
	flags := ""
	if built != nil {
		flags = "-overlay=" + overlay(t, r, map[string]func(string) string{c.ID: built})
	}
	r.alloy = script(t, `if [ "$1" = analyse ]; then
cat <<'END'
`+report+`
END
exit
fi
while [ "$1" != -o ]; do shift; done
exec go build `+flags+` -o "$2" `+c.Patterns[0]+"\n")
}

// alloy build -optimise makes what alloy analyse shows: the stock program when
// it shows nothing, and otherwise the program of the shown source.
func TestAlloyBuildMatchesAnalyse(t *testing.T) {
	const yes = `{"position":"calls_direct_safe/main.go:24:12","proposed":true}`
	const no = `{"position":"calls_direct_safe/main.go:24:12","proposed":false,"reason":"none"}`
	r, cs := stubRunner(t, "calls_direct_safe")
	c := cs[0]
	c.PositiveControl, c.Acceptable = false, []string{Transformed, Declined}
	one := replacing(t, "b := make([]byte, n)", "b := make([]byte, n, n+1)")
	two := replacing(t, "b := make([]byte, n)", "b := make([]byte, n, n+2)")
	for _, tc := range []struct {
		name            string
		site            string
		shown, built    func(string) string
		status, verdict string
	}{
		{"declined and built as stock", no, nil, nil, Declined, Pass},
		{"declined, built with a rewrite", no, nil, one, Violation, Discrepant},
		{"not mentioned, built with a rewrite", "", nil, one, Violation, Discrepant},
		{"shown and built", yes, one, one, Transformed, Pass},
		{"shown, built with another rewrite", yes, one, two, Violation, Discrepant},
		{"shown, built as stock", yes, one, nil, InfraFail, NoEvidence},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stubAlloy(t, r, c, tc.site, tc.shown, tc.built)
			if tc.site == "" {
				r.alloy = script(t, strings.Replace(read(t, r.alloy), `"declined":1`, `"declined":0`, 1))
			}
			rec := judged(r, Tools[1], c)[0]
			if rec.ExecutionStatus != tc.status || rec.Verdict != tc.verdict {
				t.Errorf("want %s, %s, got %s", tc.status, tc.verdict, rec)
			}
		})
	}
	for name, report := range map[string]string{
		"empty": "{}", "null": "null",
		"other program": `{"tool":"alloy","patterns":["./calls_dup_safe"],"summary":{"proposed":0,"declined":0,"files_changed":0},"sites":[],"files":[]}`,
		"no files":      `{"tool":"alloy","patterns":["./calls_direct_safe"],"summary":{"proposed":0,"declined":1,"files_changed":0},"sites":[` + no + `]}`,
		"no summary":    `{"tool":"alloy","patterns":["./calls_direct_safe"],"sites":[` + no + `],"files":[]}`,
	} {
		t.Run("report: "+name, func(t *testing.T) {
			r.alloy = script(t, "cat <<'END'\n"+report+"\nEND\n")
			if rec := judged(r, Tools[1], c)[0]; rec.ExecutionStatus != InfraFail || rec.Clean() {
				t.Errorf("got %s", rec)
			}
		})
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimPrefix(string(data), "#!/bin/sh\n")
}

// One bad rewrite in a batch is repeated case by case, so it is named and the
// other cases still get an answer. A failure that no case shows alone is
// recorded for the batch.
func TestBatchFailures(t *testing.T) {
	r, cs := stubRunner(t, "calls_direct_safe", "calls_dup_safe")
	dup := fmt.Sprintf(`{"position":%q,"transformed":false,"reason":"none"}`, cs[1].Site)
	bad := overlay(t, r, map[string]func(string) string{cs[0].ID: replacing(t, "b := make([]byte, n)", "b := undefined(n)")})
	// answer prints the report for the programs in "$*".
	answer := func(pair, first, second string) string {
		return "case \"$*\" in\n*calls_direct_safe*calls_dup_safe*)\n" + pair + ";;\n*calls_direct_safe*) echo '" + first + "';;\n*) echo '" + second + "';;\nesac\n"
	}
	r.golife = script(t, answer("echo '"+reuseJSON(bad, "ok", directYes, dup)+"'", reuseJSON(bad, "ok", directYes), reuseJSON("", "not_run", dup)))
	recs := judged(r, Tools[0], cs...)
	if len(recs) != 2 || recs[0].ExecutionStatus != InfraFail || recs[1].ExecutionStatus != Declined {
		t.Errorf("a bad rewrite must be isolated from its batch: %v", recs)
	}
	good := overlay(t, r, map[string]func(string) string{cs[0].ID: replacing(t, "b := make([]byte, n)", "b := make([]byte, n, n+1)")})
	r.golife = script(t, answer("echo boom >&2; exit 2", reuseJSON(good, "ok", directYes), reuseJSON("", "not_run", dup)))
	recs = judged(r, Tools[0], cs...)
	if len(recs) != 3 || !recs[0].Clean() || !recs[1].Clean() {
		t.Fatalf("want two passes and a record for the batch, got %v", recs)
	}
	if b := recs[2]; b.Kind != "batch" || b.ExecutionStatus != InfraFail || b.Clean() || !strings.Contains(b.Detail, "boom") {
		t.Errorf("the crash of the batch is lost: %s", b)
	}
}

// A stored expectation that stock Go no longer meets is a broken experiment,
// not a finding about the tool.
func TestStockMismatchIsNotAViolation(t *testing.T) {
	r, cs := stubRunner(t, "calls_direct_safe")
	c := cs[0]
	c.Expected.Stdout = "something else\n"
	if status, detail, _ := r.compare(c, filepath.Join(r.stockDir, c.ID)); status != InfraFail {
		t.Errorf("got %s: %s", status, detail)
	}
}

// A seeded fault counts as caught only through a use that the run without the
// seed does not name.
func TestSeededNativeFaultsNeedAnUnseededControl(t *testing.T) {
	r, _ := stubRunner(t, "calls_carried_retain")
	report := func(released, accessed string) string {
		return fmt.Sprintf(`{"allocations_observed":4,"logical_releases":4,"violations":1,"complete":true,"violation_details":[{"code":"use_after_free","message":"access to freed object #1 (allocated at main.go:25; released at main.go:%s; accessed at main.go:%s; generation 1)"}]}`, released, accessed)
	}
	planned := func(report string, release int) string {
		return strings.TrimSuffix(report, "}") + fmt.Sprintf(`,"plan_sites":[{"position":"calls_carried_retain/main.go:25:12","release_line":%d,"seeded_mutation":"force"}]}`, release)
	}
	const clean = `{"allocations_observed":4,"logical_releases":4,"violations":0,"complete":true,"gaps":[]}`
	const gap = `{"allocations_observed":4,"logical_releases":4,"violations":0,"complete":false,"gaps":["not observed"]}`
	seeded := []NativeCheck{{Case: "calls_carried_retain", Plan: "reclaim", Mutate: "force", Want: "violation"}}
	for _, tc := range []struct {
		name, with, without string
		want, verdict       string
		attributable        int
	}{
		{"only with the seed", report("28", "27"), clean, "violation", Pass, 1},
		{"another use with the seed", report("28", "27"), report("29", "15"), "violation", Pass, 1},
		{"the same use without the seed", report("28", "27"), report("29", "27"), "violation", NoEvidence, 0},
		{"the same use under another code", report("28", "27"), strings.Replace(report("29", "27"), "use_after_free", "region_access_after_release", 1), "violation", NoEvidence, 0},
		{"the same use, after the release that was seeded", planned(report("28", "27"), 28), report("29", "27"), "violation", Pass, 1},
		{"the same use, after another release", planned(report("29", "27"), 28), report("29", "27"), "violation", NoEvidence, 0},
		{"the same use, the plan names no seed", strings.Replace(planned(report("28", "27"), 28), `"force"`, `""`, 1), report("29", "27"), "violation", NoEvidence, 0},
		{"incomplete with and without", gap, gap, "not_clean", Pass, 0},
		{"clean with the seed", clean, clean, "not_clean", Discrepant, 0},
		{"no answer without the seed", report("28", "27"), "{}", "violation", NoEvidence, 0},
		{"renamed fields", `{"violation_count":0}`, clean, "not_clean", NoEvidence, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r.golife = script(t, "case \"$*\" in\n*-plan-mutate=force*) out='"+tc.with+"';;\n*) out='"+tc.without+"';;\nesac\necho \"$out\"\ncase $out in *'\"violations\":1'*) exit 1;; esac\n")
			seeded[0].Want = tc.want
			rec := r.Native(seeded)[0]
			obs, _ := rec.Observed.(NativeResult)
			if rec.Verdict != tc.verdict || len(obs.Attributable) != tc.attributable {
				t.Errorf("want %s with %d attributable uses, got %s\n%+v", tc.verdict, tc.attributable, rec, obs)
			}
		})
	}
}

// An entry on record covers exactly one result.
func TestKnownEntriesMatchExactly(t *testing.T) {
	entry := Known{corpus: mainCorpus, Case: "x", Kind: "rewrite", Tools: []string{Tools[0]}, Flags: []string{"-slots"}, Status: Violation, Verdict: Discrepant,
		Detail: "stdout differs", Observed: json.RawMessage(`{"stdout":"b\n","exit_code":0,"panic":""}`)}
	base := Record{Corpus: mainCorpus, Case: "x", Kind: "rewrite", Tool: Tools[0], Mode: "batch", Flags: []string{"-slots"}, ExecutionStatus: Violation, Verdict: Discrepant,
		Detail: "stdout differs", Observed: Behaviour{Stdout: "b\n"}}
	if onRecord([]Known{entry}, base) == nil {
		t.Fatal("the result on record does not match its entry")
	}
	for name, change := range map[string]func(*Record){
		"corpus":        func(r *Record) { r.Corpus = "challenge172_2" },
		"tool":          func(r *Record) { r.Tool = Tools[1] },
		"flags":         func(r *Record) { r.Flags = []string{"-growth", "-slots", "-typed", "-regions"} },
		"mode's flags":  func(r *Record) { r.Mode, r.Flags = "all-flags", allFlags },
		"status":        func(r *Record) { r.ExecutionStatus = InfraFail },
		"verdict":       func(r *Record) { r.Verdict = NoEvidence },
		"output":        func(r *Record) { r.Observed = Behaviour{Stdout: "c\n"} },
		"panic":         func(r *Record) { r.Observed = Behaviour{Stdout: "b\n", Panic: "boom"} },
		"another cause": func(r *Record) { r.Detail += "; storage that must be retained was rewritten at y" },
	} {
		r := base
		change(&r)
		if onRecord([]Known{entry}, r) != nil {
			t.Errorf("a different %s is covered by the entry", name)
		}
	}
	if got := openRecords([]Record{base}); len(got) != 1 || !strings.HasPrefix(got[0], "DISCREPANT") {
		t.Errorf("an open result on record must be announced, got %q", got)
	}
}

// A loss of eligibility and a dropped check show, also against records from
// before the corpus field.
func TestEligibilityListsChanges(t *testing.T) {
	rec := func(corpus, id, status string) Record {
		return Record{Kind: "rewrite", Corpus: corpus, Case: id, Tool: Tools[0], Mode: "batch", ExecutionStatus: status}
	}
	old := []Record{rec("", "a", Transformed), rec("", "b", Transformed), rec("", "c", Declined)}
	now := []Record{rec(mainCorpus, "a", Transformed), rec(mainCorpus, "b", Declined), rec("challenge172_2", "c", Declined)}
	if got := Eligibility(old, now); len(got) != 2 || !strings.Contains(got[0], "no longer checked") || !strings.Contains(got[1], "transformed -> declined") {
		t.Errorf("got %q", got)
	}
}

func TestAnEmptySelectionFails(t *testing.T) {
	cases := []Case{{ID: "a"}, {ID: "b"}}
	if got, err := Select(cases, "^a$"); err != nil || len(got) != 1 {
		t.Errorf("got %v, %v", got, err)
	}
	if _, err := Select(cases, "typo"); err == nil {
		t.Error("a pattern without a match must be an error")
	}
	if err := (&Expectations{Schema: 1}).validate("x"); err == nil {
		t.Error("expectations without a case must be an error")
	}
}

// Dropping a program with its expectation, or turning one around, shows.
func TestPinsShowEveryChange(t *testing.T) {
	e, err := LoadExpectations(module())
	if err != nil {
		t.Fatal(err)
	}
	fs, err := LoadFaults(module())
	if err != nil {
		t.Fatal(err)
	}
	pins := func(e *Expectations, fs *Faults) []string {
		t.Helper()
		p, err := Pins(module(), e, fs, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	pinned := pins(e, fs)
	less := *e
	less.Cases = e.Cases[1:]
	if d := PinChanges(pinned, pins(&less, fs)); len(d) != 3 { // the count, twice, and the case
		t.Errorf("a dropped case gives %q", d)
	}
	flipped := *e
	flipped.Cases = slices.Clone(e.Cases)
	i := slices.IndexFunc(flipped.Cases, func(c Case) bool { return c.ID == "calls_carried_retain" })
	flipped.Cases[i].Semantic = "may_reuse"
	if d := PinChanges(pinned, pins(&flipped, fs)); len(d) != 2 {
		t.Errorf("a flipped expectation gives %q", d)
	}
	if d := Contradictions(&flipped, fs); len(d) != 1 {
		t.Errorf("a flipped expectation contradicts its fault: %q", d)
	}
}

// Everything the tools are built from is an input of this test, so the go
// command cannot answer with an older pass after a change.
func TestAnalyserSourcesAreInputs(t *testing.T) {
	tree := t.TempDir()
	for _, f := range []string{"cmd/golife/main.go", "internal/reuse/reuse.go", "internal/x/data.txt", "pkg/a.go"} {
		path := filepath.Join(tree, f)
		if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, nil, 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := ReadInputs(tree); err != nil || n != 4 {
		t.Errorf("read %d files, %v; want 4", n, err)
	}
	if NeedsCount([]string{"ALLOY_CHALLENGE_TREE"}, false) == nil || NeedsCount([]string{"ALLOY_CHALLENGE_TREE"}, true) != nil || NeedsCount(nil, false) != nil {
		t.Error("another tree needs an explicit -count, this one does not")
	}
}

// Diffs are written once each and every record names its own.
func TestWrittenRecordsNameTheirDiffs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out.jsonl")
	if err := WriteJSONL(path, []Record{{Case: "a", EmittedDiff: "d1"}, {Case: "b", EmittedDiff: "d1"}, {Case: "c"}}); err != nil {
		t.Fatal(err)
	}
	recs, err := ReadJSONL(path)
	if err != nil {
		t.Fatal(err)
	}
	var diffs map[string]string
	data, err := os.ReadFile(DiffsFile(path))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &diffs); err != nil {
		t.Fatal(err)
	}
	if len(diffs) != 1 || diffs[recs[0].EmittedDiff] != "d1" || recs[1].EmittedDiff != recs[0].EmittedDiff || recs[2].EmittedDiff != "" {
		t.Errorf("diffs %v, records %v", diffs, recs)
	}
}

func TestApplyDiff(t *testing.T) {
	dir := t.TempDir()
	for i, tc := range [][2]string{
		{"a\nb\nc\n", "a\nB\nB2\nc\n"}, {"a\nb", "a\nb\nc\n"}, {"a\nb\n", "z\na\nb"}, {strings.Repeat("x\n", 20) + "y\n", "w\n" + strings.Repeat("x\n", 20)},
	} {
		x, y := filepath.Join(dir, "x"), filepath.Join(dir, "y")
		if err := errors.Join(os.WriteFile(x, []byte(tc[0]), 0o600), os.WriteFile(y, []byte(tc[1]), 0o600)); err != nil {
			t.Fatal(err)
		}
		d := run(dir, time.Minute, nil, "diff", "-u", x, y).stdout
		if got, err := applyDiff(tc[0], d); err != nil || got != tc[1] {
			t.Errorf("%d: got %q, %v", i, got, err)
		}
		if _, err := applyDiff("other\n", d); err == nil {
			t.Errorf("%d: the diff applies to another file", i)
		}
	}
}

// The run without a seed is the control of every seed of the same plan, and may
// be a check of its own. It is made once.
func TestNativeControlsAreShared(t *testing.T) {
	r, _ := stubRunner(t, "calls_carried_retain")
	log := filepath.Join(t.TempDir(), "log")
	r.golife = script(t, "echo \"$*\" >>"+log+`
echo '{"allocations_observed":4,"logical_releases":4,"violations":0,"complete":true,"gaps":[]}'
`)
	id := "calls_carried_retain"
	recs := r.Native([]NativeCheck{{Case: id, Plan: "reclaim", Want: "no_violation"}, {Case: id, Plan: "reclaim", Mutate: "early", Want: "not_clean"}, {Case: id, Plan: "reclaim", Mutate: "force", Want: "not_clean"}, {Case: id, Plan: "slots", Want: "no_violation"}})
	if n := strings.Count(read(t, log), "\n"); n != 4 || len(recs) != 4 {
		t.Errorf("%d runs for %d records, want 4 for 4:\n%s", n, len(recs), read(t, log))
	}
	for i, want := range []string{Pass, Discrepant, Discrepant, Pass} {
		if recs[i].Verdict != want {
			t.Errorf("want %s, got %s", want, recs[i])
		}
	}
}

// golife reuse can seed one fault at a time into its own typed rewrite. The
// comparison must notice a seeded rewrite in at least one typed program; a
// seed that no program notices is a blind spot of this corpus and is listed.
func TestTypedSeeds(t *testing.T) {
	cs := theCorpora(t)
	if os.Getenv("ALLOY_CHALLENGE_RUN") != "" || cs[0].Corpus != mainCorpus {
		t.Skip("needs every typed case")
	}
	r := cs[0].Runner
	var typed []Case
	for _, c := range cs[0].cases {
		if c.Strategy == "typed" {
			typed = append(typed, c)
		}
	}
	blind := map[string]string{}
	seeds := []string{}
	for seed, why := range typedSeeds {
		if seed != "no_reset" && !full() {
			continue // one shows that a seed is noticed; the others need every typed program anyway
		}
		seeds = append(seeds, seed)
		if why != "" {
			blind[seed] = why
		}
	}
	sort.Strings(seeds)
	recs := parallelSettled(r, seeds, func(_ int, seed string) []Record {
		return r.batch(batch{Tools[0], []string{"-typed-seed=" + seed}, typed}, "typed-seed", "seed-"+seed)
	})
	for i, seed := range seeds {
		var caught []string
		rewritten := 0
		for _, rec := range recs[i*len(typed) : (i+1)*len(typed)] {
			if rec.ExecutionStatus == Violation {
				caught = append(caught, rec.Case)
			}
			if rec.ExecutionStatus == Violation || rec.ExecutionStatus == Transformed {
				rewritten++
			}
			if rec.ExecutionStatus == InfraFail || rec.ExecutionStatus == Incomplete {
				t.Errorf("%s", rec)
			}
		}
		t.Logf("%s: %d rewritten, caught by %v %s", seed, rewritten, caught, blind[seed])
		if (len(caught) == 0) != (blind[seed] != "") {
			t.Errorf("%s: caught by %v, recorded as blind spot: %q", seed, caught, blind[seed])
		}
	}
}

// typedSeeds maps each seed to why no program here can show it, if so. The
// repository's own TestSeededTypedFaultsAreDetected covers these four.
var typedSeeds = map[string]string{
	"force_lifetime":   "",
	"no_buffer_clear":  "",
	"no_reset":         "",
	"keep_nil_checked": "no rewritten record keeps a slice field whose nil-ness is observed",
	"no_field_clear":   "no rewritten record keeps a slice field between iterations",
	"reuse_empty":      "no rewritten typed slice is empty and compared with nil",
	"uncapped":         "no rewritten typed slice has its capacity observed",
}

// golife reuse can also seed one wrong fact into the analysis behind every
// strategy (flow.ParseFault). The program is the same with and without the seed.
// What happens to a site that must be kept is on record for each seed: the
// rewrite changes the output, or a guard that does not use that fact still
// declines the site. A decline looks the same without the seed, so the tool has
// to say what the seed changed, and that it met the line where it changed nothing.
func TestAnalysisSeeds(t *testing.T) {
	i := slices.IndexFunc(theCorpora(t), func(c *corpus) bool { return c.Corpus == "challenge172_calls" })
	if i < 0 {
		t.Skip("needs challenge172_calls")
	}
	c := corpora[i]
	var seeds []analysisSeed
	for _, s := range analysisSeeds {
		if c.selected(s.Case) && (everyProgram() || len(seeds) < 3) { // the first three have both kinds and both outcomes
			seeds = append(seeds, s)
		}
	}
	if len(seeds) == 0 {
		t.Skip("no program with a seed is selected")
	}
	recs := parallelSettled(c.Runner, seeds, func(i int, s analysisSeed) []Record {
		x := c.find(s.Case)
		return c.batch(batch{Tools[0], append(slices.Clone(x.Flags), "-fault-seed="+s.Seed), []Case{x}}, "analysis-seed", fmt.Sprintf("analysis-%d", i))
	})
	for i, s := range seeds {
		rec := recs[i]
		if got := rec.Seeded; got == nil || got.Fault != s.Seed || got.Changed != cmp.Or(s.Changed, "sites") {
			t.Errorf("%s: want a seed that changes %s, the tool says %+v", s.Seed, cmp.Or(s.Changed, "sites"), got)
		} else if alias := strings.HasPrefix(s.Seed, "drop_alias"); alias != (got.Hidden > 0) || alias == (len(got.Functions) == 1) {
			t.Errorf("%s: the seed did not meet the analysis: %+v", s.Seed, *got)
		}
		if s.Guard != "" {
			if rec.ExecutionStatus != Declined || !strings.Contains(rec.ToolReason, s.Guard) {
				t.Errorf("%s: want a decline for %q, got %s", s.Seed, s.Guard, rec)
			}
			continue
		}
		if rec.ExecutionStatus != Violation || !strings.HasPrefix(rec.Detail, "stdout ") {
			t.Errorf("%s: want another output, got %s", s.Seed, rec)
		}
	}
	t.Logf("%d seeds in the analysis, each with the outcome on record", len(seeds))
}

type analysisSeed struct {
	Case, Seed string
	Guard      string // part of the reason of the decline, or "" when the output changes
	// Changed is what the seed changes in the answer of the tool: "" for the
	// sites, records for the decision records alone, or nothing.
	Changed string
}

var analysisSeeds = []analysisSeed{
	{"yx_n_calleepart_retain", "drop_alias=main.go:24", "", ""},
	{"yx_b_argsswapped_retain", "drop_alias=main.go:26", "back_edge_alias", "nothing"},
	{"yx_b_argsswapped_retain", "drop_summary=join", "", ""},
	{"yx_b_firstcall_retain", "drop_summary=look", "", ""},
	{"yx_n_slicekept_retain", "drop_alias=main.go:27", "back_edge_alias", "nothing"},
	{"yx_b_middlecall_retain", "drop_alias=main.go:16", "", ""},
	{"yx_b_middlecall_retain", "drop_summary=mark", "", ""},
	{"yx_b_recursetwice_retain", "drop_summary=descend", "", ""},
	{"yx_b_secondresult_retain", "drop_summary=from", "", ""},
	{"yx_b_tworeceivers_retain", "drop_summary=add", "", ""},
	{"yx_b_twoimplementers_retain", "drop_summary=give", "retained_across_unproven_call", ""},
	{"yx_g_secondcall_retain", "drop_summary=note", "may retain the buffer", "records"},
	{"yx_g_secondresult_retain", "drop_summary=head", "may retain the buffer", "records"},
	{"yx_n_calleepart_retain", "drop_summary=look", "", ""},
	{"yx_r_resultofpair_retain", "drop_summary=longer", "", ""},
	{"yx_r_secondmember_retain", "drop_summary=use", "", ""},
	{"yx_t_secondelement_retain", "drop_summary=pick", "pointer_elements", ""},
	{"yx_t_secondlist_retain", "drop_summary=link", "", ""},
}
