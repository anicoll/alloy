package challenge172

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The tests below cover what a second independent review found: a report that
// contradicts its own output, a native or plan check without an answer, and
// lists that could grow or go stale unseen.

const pairText = `package main

import "fmt"

func main() {
	for i := range 3 {
		var outer []byte
		var inner []byte
		for j := range 4 {
			outer = append(outer, byte(i+j))
			inner = append(inner, make([]byte, 1)...)
		}
		fmt.Println(outer, inner)
	}
}
`

// oneProgram gives a runner for a program of this text in a directory of its own.
func oneProgram(t *testing.T, text string, c Case) (*Runner, Case) {
	t.Helper()
	c.ID, c.Family, c.Patterns = "one", "f", []string{"./one"}
	r := tempCorpus(t, map[string]string{"go.mod": goMod, "one/main.go": text, "beside/lib.go": "package beside\n\nvar N = 1\n"}, c)
	if r.stockErr[c.ID] != "" {
		t.Fatal(r.stockErr[c.ID])
	}
	got, err := r.observe(filepath.Join(r.stockDir, c.ID), "")
	if err != nil {
		t.Fatal(err)
	}
	got.Stderr = ""
	c.Expected = got
	return r, c
}

func siteAt(line, column int, yes bool) string {
	return fmt.Sprintf(`{"position":"one/main.go:%d:%d","transformed":%v,"kind":"growth","reason":"x"}`, line, column, yes)
}

// What the report says about a site is held against the statement of that site,
// also where no expectation names it and where the statement makes no storage.
func TestADeclinedSiteIsUnchanged(t *testing.T) {
	r, c := oneProgram(t, pairText, Case{Strategy: "growth", Site: "one/main.go:7:7", Semantic: "may_reuse", Acceptable: []string{Transformed, Declined}})
	const outer, inner = "var outer []byte\n", "var inner []byte\n"
	const outerNew, innerNew = "outer := make([]byte, 0, 8)\n", "inner := make([]byte, 0, 8)\n"
	const grows, growsNew = "inner = append(inner, make", "inner = append(inner[:len(inner):len(inner)], make"
	yes := siteAt(7, 7, true)
	for _, tc := range []struct {
		name, line string // line is a line directive before inner
		edits      []string
		sites      []string
		status     string
		detail     string
	}{
		{"control", "", []string{outer, outerNew}, []string{yes, siteAt(8, 7, false), siteAt(11, 12, false), siteAt(11, 30, false)}, Transformed, ""},
		{"another is rewritten and not reported", "", []string{outer, outerNew, inner, innerNew}, []string{yes}, InfraFail, "changes the allocation at one/main.go:8:3, the report does not say so"},
		{"a declined slice is given another value", "", []string{outer, outerNew, inner, inner + "\t\tinner = make([]byte, 0, 8)\n"}, []string{yes, siteAt(8, 7, false)}, InfraFail, "declines one/main.go:8:7, the emitted source assigns again"},
		{"another is rewritten and reported as declined", "", []string{outer, outerNew, inner, innerNew}, []string{yes, siteAt(8, 7, false)}, InfraFail, "declines one/main.go:8:7"},
		{"a declined append is changed", "", []string{outer, outerNew, grows, growsNew}, []string{yes, siteAt(11, 5, false)}, InfraFail, "declines one/main.go:11:5"},
		{"a declined site is changed that a directive moves", "//line one.go:100\n", []string{outer, outerNew, grows, growsNew}, []string{yes, strings.Replace(siteAt(103, 5, false), "main.go:103:5", "one.go:103", 1)}, InfraFail, "declines one/one.go:103,"},
		{"only its name is changed", "", []string{outer, outerNew, inner, "var grown []byte\n", "inner = append(inner,", "grown = append(grown,", "Println(outer, inner)", "Println(outer, grown)"},
			[]string{yes, siteAt(8, 7, true), siteAt(11, 30, false)}, InfraFail, "has no expectation"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(r.Module, "one/main.go")
			was := strings.Replace(pairText, "\t\t"+inner, tc.line+"\t\t"+inner, 1)
			if err := os.WriteFile(path, []byte(was), 0o600); err != nil {
				t.Fatal(err)
			}
			now := was
			for i := 0; i < len(tc.edits); i += 2 {
				now = replacing(t, tc.edits[i], tc.edits[i+1])(now)
			}
			stubReuse(t, r, "", reuseJSON(overlayOf(t, path, now), "ok", tc.sites...))
			rec := judged(r, Tools[0], c)[0]
			if rec.ExecutionStatus != tc.status || rec.Clean() != (tc.status == Transformed) || !strings.Contains(rec.Detail, tc.detail) {
				t.Errorf("want %s (%s), got %s", tc.status, tc.detail, rec)
			}
			if tc.name == "only its name is changed" && strings.Contains(rec.Detail, "declines") {
				t.Errorf("what is appended to a renamed slice is unchanged: %s", rec)
			}
		})
	}
}

// An inserted assignment gives a slice other storage while its declaration
// stands. The output is that of stock Go here, and the report says "declined".
func TestAnInsertedAssignmentToARetainedSiteIsNoticed(t *testing.T) {
	const outer, inner = "var outer []byte\n", "var inner []byte\n"
	const outerNew = "outer := make([]byte, 0, 8)\n"
	c := Case{Strategy: "growth", Site: "one/main.go:8:7", Semantic: "must_retain", Acceptable: []string{Declined}, Also: []SiteExpectation{{"one/main.go:7:7", "may_reuse"}}}
	r, c := oneProgram(t, pairText, c)
	for _, tc := range []struct {
		name, now string
		noticed   bool
	}{
		{"control", inner, false},
		{"another variable is assigned", inner + "\t\touter = outer[:0]\n", false}, // its rewrite may need that
		{"an element is written", inner + "\t\tif len(inner) > 0 {\n\t\t\tinner[0] = 0\n\t\t}\n", false},
		{"make", inner + "\t\tinner = make([]byte, 0, 8)\n", true},
		{"a slice kept elsewhere", inner + "\t\tinner = outer[4:4:4]\n", true},
		{"with another variable", inner + "\t\tinner, _ = make([]byte, 0, 8), 0\n", true},
		{"in the inner loop", inner, true},
	} {
		now := replacing(t, inner, tc.now)(replacing(t, outer, outerNew)(pairText))
		if tc.name == "in the inner loop" {
			now = replacing(t, "\t\t\tinner = append", "\t\t\tif j == 0 {\n\t\t\t\tinner = make([]byte, 0, 8)\n\t\t\t}\n\t\t\tinner = append")(now)
		}
		stubReuse(t, r, "", reuseJSON(overlayOf(t, filepath.Join(r.Module, "one/main.go"), now), "ok", siteAt(7, 7, true), siteAt(8, 7, false)))
		rec := judged(r, Tools[0], c)[0]
		if tc.noticed && (rec.Verdict != Discrepant || !strings.Contains(rec.Detail, "must be retained was rewritten at one/main.go:8:7")) || !tc.noticed && !rec.Clean() {
			t.Errorf("%s: %s", tc.name, rec)
		}
	}
}

// Where equal statements hide which of them was rewritten, a change that may be
// that of a site of the case is never dropped.
func TestAnAmbiguousChangeOfASiteIsKept(t *testing.T) {
	const text = "package main\n\nimport \"fmt\"\n\nfunc main() {\n\tvar b []byte\n\t{\n\t\tvar b []byte\n\t\t_ = b\n\t}\n\tb = append(b, 1)\n\tb = append(b, 1)\n\tfmt.Println(b)\n}\n"
	const retain, reuse = "must_retain", "may_reuse"
	for _, tc := range []struct {
		name, old, new string
		site, also     string
		reported       int
		status         string
	}{
		{"the target makes storage", "\tvar b []byte\n\t{", "\tb := make([]byte, 0, 8)\n\t{", "one/main.go:6:6", "", 6, Incomplete},
		{"the target makes none", "\tb = append(b, 1)\n\tb = append(b, 1)", "\tb = append(b[:len(b):len(b)], 1)\n\tb = append(b, 1)", "one/main.go:11:6", "", 11, Incomplete},
		{"a second site makes none", "\tb = append(b, 1)\n\tb = append(b, 1)", "\tb = append(b[:len(b):len(b)], 1)\n\tb = append(b, 1)", "one/main.go:6:6", "one/main.go:12:6", 6, Incomplete},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := Case{Strategy: "growth", Site: tc.site, Semantic: retain, Acceptable: []string{Declined}}
			if tc.also != "" {
				c.Also = []SiteExpectation{{tc.also, retain}}
			}
			r, c := oneProgram(t, text, c)
			// Another statement is rewritten honestly, so that the diff is explained.
			first := strings.Replace(text, "\tfmt.Println(b)", "\tz := new(int)\n\t_ = z\n\tfmt.Println(b)", 1)
			if err := os.WriteFile(filepath.Join(r.Module, "one/main.go"), []byte(first), 0o600); err != nil {
				t.Fatal(err)
			}
			c.Also = append(c.Also, SiteExpectation{"one/main.go:13:7", reuse})
			now := replacing(t, tc.old, tc.new)(replacing(t, "z := new(int)", "z := new(int8)")(first))
			stubReuse(t, r, "", reuseJSON(overlayOf(t, filepath.Join(r.Module, "one/main.go"), now), "ok", siteAt(13, 7, true), siteAt(tc.reported, 6, false)))
			if rec := judged(r, Tools[0], c)[0]; rec.ExecutionStatus != tc.status || rec.Clean() || !strings.Contains(rec.Detail, "equal statements") {
				t.Errorf("want %s, got %s", tc.status, rec)
			}
		})
	}
}

func TestWhatAllocates(t *testing.T) {
	for text, want := range map[string]bool{
		"x := make([]int, 1)": true, "x := new(int)": true, "x := &T{}": true, "x := T{}": false, "x := [2]int{}": false,
		"var x []int": true, "var x []int = y": false, "var x [4]int": false, "var x T": false,
		"x := []int{}": true, "x = []int{1}": true, "x := []int(nil)": true, "x := []byte(s)": true,
		"x := append(y, 1)": true, "x = append(y, 1)": true, "var x = append(y, 1)": true, "x := append(x, 1)": true, "z = f(append(x, 1))": true,
		"x = append(x, 1)": false, "x = append(x[:0], 1)": false, "s.x = append(s.x, 1)": false, "a[i], n = append(a[i], 1), 2": false,
		"x = append(x, make([]int, 1)...)": true, "x = append(x, append(y, 1)...)": true, "x, y = append(y, 1), append(x, 1)": true,
		"f := func() { x := make([]int, 1) }": false, "use(make([]int, 1))": true, "return []int{}": true, "use(x)": false,
	} {
		got, err := parseStatements("x.go", []byte("package p\n\nfunc f() []int {\n\t"+text+"\n}\n"))
		if err != nil {
			t.Fatal(err)
		}
		if len(got) == 0 || got[0].allocates != want {
			t.Errorf("%s: want %v, got %+v", text, want, got)
		}
	}
}

// A change outside the directories of the programs that were asked about is
// never clean, also beside an honest rewrite and in a batch.
func TestAChangeOutsideTheProgramsIsNotClean(t *testing.T) {
	r, c := oneProgram(t, pairText, Case{Strategy: "growth", Site: "one/main.go:7:7", Semantic: "may_reuse", Acceptable: []string{Transformed, Declined}})
	edit := replacing(t, "var outer []byte\n", "outer := make([]byte, 0, 8)\n")(pairText)
	ov := overlayOf(t, filepath.Join(r.Module, "one/main.go"), edit)
	var both struct{ Replace map[string]string }
	if err := json.Unmarshal([]byte(read(t, ov)), &both); err != nil {
		t.Fatal(err)
	}
	report := reuseJSON(ov, "ok", siteAt(7, 7, true))
	stubReuse(t, r, "", report)
	if rec := judged(r, Tools[0], c)[0]; !rec.Clean() {
		t.Fatalf("control: %s", rec)
	}
	lib := filepath.Join(t.TempDir(), "lib.go")
	both.Replace[filepath.Join(r.Module, "beside/lib.go")] = lib
	data, err := json.Marshal(both)
	if err := errors.Join(err, os.WriteFile(lib, []byte("package beside\n\nvar N = 2\n"), 0o600), os.WriteFile(ov, data, 0o600)); err != nil {
		t.Fatal(err)
	}
	if rec := judged(r, Tools[0], c)[0]; rec.ExecutionStatus != InfraFail || rec.Clean() || !strings.Contains(rec.Detail, "beside/lib.go, which is no part of the program") {
		t.Errorf("got %s", rec)
	}
}

// A native run is an answer only with an exit status that golife has for one,
// a report that agrees with it, and something that the run saw.
func TestANativeRunWithoutAnAnswerIsNotClean(t *testing.T) {
	r, _ := stubRunner(t, "calls_carried_retain")
	const clean = `{"allocations_observed":4,"logical_releases":4,"violations":0,"complete":true}`
	const gap = `{"allocations_observed":4,"logical_releases":4,"violations":0,"complete":false,"gaps":["g"]}`
	const bad = `{"allocations_observed":4,"logical_releases":4,"violations":1,"complete":true,"violation_details":[{"code":"use_after_free","message":"m"}]}`
	const nothing = `{"allocations_observed":0,"logical_releases":0,"violations":0,"complete":false,"gaps":["g"]}`
	for _, tc := range []struct {
		name, report string
		exit         int
		want         string
		status       string
		verdict      string
	}{
		{"clean", clean, 0, "no_violation", Unchanged, Pass},
		{"violation", bad, 1, "violation", Violation, Pass},
		{"gap", gap, 0, "not_clean", Incomplete, Pass},
		{"a gap is not a clean run", gap, 0, "no_violation", Incomplete, NoEvidence},
		{"crash, no violation wanted", clean, 2, "no_violation", InfraFail, NoEvidence},
		{"crash, not clean wanted", gap, 2, "not_clean", InfraFail, NoEvidence},
		{"crash, violation wanted", bad, 2, "violation", InfraFail, NoEvidence},
		{"killed", clean, 137, "no_violation", InfraFail, NoEvidence},
		{"fails with a clean report", clean, 1, "no_violation", InfraFail, NoEvidence},
		{"succeeds with a violation", bad, 0, "violation", InfraFail, NoEvidence},
		{"incomplete without a gap", strings.Replace(gap, "gaps", "missing", 1), 0, "not_clean", InfraFail, NoEvidence},
		{"nothing seen, not clean wanted", nothing, 1, "not_clean", Incomplete, NoEvidence},
		{"nothing seen, no violation wanted", nothing, 0, "no_violation", Incomplete, NoEvidence},
		{"renamed counts", strings.Replace(clean, "logical_releases", "releases", 1), 0, "no_violation", InfraFail, NoEvidence},
	} {
		r.golife = script(t, fmt.Sprintf("echo '%s'\nexit %d\n", tc.report, tc.exit))
		if rec := r.Native([]NativeCheck{{Case: "calls_carried_retain", Plan: "reclaim", Want: tc.want}})[0]; rec.ExecutionStatus != tc.status || rec.Verdict != tc.verdict {
			t.Errorf("%s: want %s, %s, got %s", tc.name, tc.status, tc.verdict, rec)
		}
	}
	// The control of a seeded fault has to see something too.
	r.golife = script(t, "case \"$*\" in\n*-plan-mutate=*) echo '"+bad+"'; exit 1;;\nesac\necho '"+nothing+"'\nexit 1\n")
	if rec := r.Native([]NativeCheck{{Case: "calls_carried_retain", Plan: "reclaim", Mutate: "force", Want: "violation"}})[0]; rec.Clean() || rec.ExecutionStatus != InfraFail {
		t.Errorf("a control that saw nothing: %s", rec)
	}
}

func TestAPlanWithoutAnAnswerIsNotClean(t *testing.T) {
	r, _ := stubRunner(t, "cf_release_single")
	check := r.Exp.PlanChecks[slices.IndexFunc(r.Exp.PlanChecks, func(p PlanCheck) bool { return p.Case == "cf_release_single" })]
	const site = `{"position":"cf_release_single/main.go:13:11","decision":"candidate","releases":[{"function":"x.finish","kind":"load_scalar","position":"cf_release_single/main.go:7:12"}]}`
	report := func(s string) string { return `{"sites":[` + s + `]}` }
	for _, tc := range []struct {
		name, report string
		exit         int
		status       string
	}{
		{"control", report(site), 0, ""},
		{"crash", report(site), 2, InfraFail},
		{"failure", report(site), 1, InfraFail},
		{"renamed sites", `{"allocations":[` + site + `]}`, 0, InfraFail},
		{"renamed releases", report(strings.Replace(site, `"releases"`, `"deaths"`, 1)), 0, Incomplete},
		{"renamed decision", report(strings.Replace(site, `"decision"`, `"verdict"`, 1)), 0, InfraFail},
		{"renamed function", report(strings.Replace(site, `"function"`, `"in"`, 1)), 0, InfraFail},
		{"renamed position of a release", report(strings.Replace(site, `"position":"cf_release_single/main.go:7:12"`, `"at":"x"`, 1)), 0, InfraFail},
		{"no release on a path", report(strings.Replace(site, "x.finish", "x.other", 1)), 0, Incomplete},
		{"a second release on the path", report(strings.Replace(site, `"releases":[`, `"releases":[{"function":"x.finish","kind":"exit"},`, 1)), 0, "discrepant"},
	} {
		r.golife = script(t, fmt.Sprintf("echo '%s'\nexit %d\n", tc.report, tc.exit))
		rec := r.Plans([]PlanCheck{check})[0]
		if tc.status == "" {
			if !rec.Clean() {
				t.Errorf("%s: %s", tc.name, rec)
			}
		} else if tc.status == "discrepant" {
			if rec.Verdict != Discrepant {
				t.Errorf("%s: %s", tc.name, rec)
			}
		} else if rec.ExecutionStatus != tc.status || rec.Verdict != NoEvidence {
			t.Errorf("%s: want %s without evidence, got %s", tc.name, tc.status, rec)
		}
	}
}

// A named decline is an acceptable answer where the check says so, and nothing
// that only looks empty is one. The positive control accepts no decline.
func TestADeclinedPlanIsNamed(t *testing.T) {
	const branch, single = "cf_release_branch", "cf_release_single"
	r, _ := stubRunner(t, branch, single)
	check := func(id string) PlanCheck {
		return r.Exp.PlanChecks[slices.IndexFunc(r.Exp.PlanChecks, func(p PlanCheck) bool { return p.Case == id })]
	}
	at := func(id, pos, decision, rest string) string {
		return fmt.Sprintf(`{"position":"%s/main.go:%s","decision":%q%s}`, id, pos, decision, rest)
	}
	const met, notMet = `,"conditions":[{"code":"not_in_loop","ok":true}]`, `,"conditions":[{"code":"not_in_loop","ok":true},{"code":"terminal_release_point","ok":false}]`
	const release = `,"releases":[{"function":"x.finish","kind":"load_scalar","position":"cf_release_branch/main.go:9:12"}]`
	const twice = `,"releases":[{"function":"x.finish","kind":"load_scalar","position":"cf_release_branch/main.go:9:12"},{"function":"x.finish","kind":"exit"}]`
	for _, tc := range []struct {
		name, id, sites string
		exit            int
		status, verdict string
	}{
		{"declined", branch, at(branch, "16:11", "unknown", notMet), 0, Declined, Pass},
		{"one release", branch, at(branch, "16:11", "candidate", met+release), 0, Unchanged, Pass},
		{"two releases on a path", branch, at(branch, "16:11", "candidate", met+twice), 0, Unchanged, Discrepant},
		{"two releases beside a named condition", branch, at(branch, "16:11", "candidate", notMet+twice), 0, Unchanged, Discrepant},
		{"declined, crash", branch, at(branch, "16:11", "unknown", notMet), 2, InfraFail, NoEvidence},
		{"another site is declined", branch, at(branch, "20:11", "unknown", notMet), 0, InfraFail, NoEvidence},
		{"no site", branch, "", 0, InfraFail, NoEvidence},
		{"no condition", branch, at(branch, "16:11", "unknown", ""), 0, Incomplete, NoEvidence},
		{"no condition is named as not met", branch, at(branch, "16:11", "unknown", met), 0, Incomplete, NoEvidence},
		{"renamed code", branch, at(branch, "16:11", "unknown", strings.ReplaceAll(notMet, "code", "name")), 0, Incomplete, NoEvidence},
		{"an unknown condition", branch, at(branch, "16:11", "unknown", strings.ReplaceAll(notMet, "terminal_release_point", "todo")), 0, Incomplete, NoEvidence},
		{"an unknown condition beside a known one", branch, at(branch, "16:11", "unknown", strings.Replace(notMet, "[", `[{"code":"todo","ok":false},`, 1)), 0, Declined, Pass},
		{"renamed ok", branch, at(branch, "16:11", "unknown", strings.ReplaceAll(notMet, "ok", "holds")), 0, Incomplete, NoEvidence},
		{"renamed decision", branch, strings.Replace(at(branch, "16:11", "unknown", notMet), "decision", "verdict", 1), 0, InfraFail, NoEvidence},
		{"a candidate without releases", branch, at(branch, "16:11", "candidate", notMet), 0, Incomplete, NoEvidence},
		{"a region without releases", branch, at(branch, "16:11", "region_candidate", notMet), 0, Incomplete, NoEvidence},
		{"only the first release", branch, at(branch, "16:11", "unknown", notMet+`,"release":{"function":"x.finish"}`), 0, Incomplete, NoEvidence},
		{"declined and released", branch, at(branch, "16:11", "unknown", notMet+release), 0, InfraFail, NoEvidence},
		{"one entry declines, one releases twice", branch, at(branch, "16:11", "unknown", notMet) + "," + at(branch, "16:7", "candidate", met+twice), 0, Unchanged, Discrepant},
		{"the positive control is declined", single, at(single, "13:11", "unknown", notMet), 0, Declined, NoEvidence},
	} {
		r.golife = script(t, fmt.Sprintf("echo '{\"sites\":[%s]}'\nexit %d\n", tc.sites, tc.exit))
		if rec := r.Plans([]PlanCheck{check(tc.id)})[0]; rec.ExecutionStatus != tc.status || rec.Verdict != tc.verdict || tc.status == Declined && !strings.Contains(rec.Detail, "terminal_release_point") {
			t.Errorf("%s: want %s, %s, got %s", tc.name, tc.status, tc.verdict, rec)
		}
	}
	// A control with two paths needs a release on each.
	both := check(branch)
	both.PositiveControl, both.Acceptable = true, []string{Unchanged}
	r.golife = script(t, "echo '{\"sites\":["+at(branch, "16:11", "candidate", met+release)+"]}'\n")
	if rec := r.Plans([]PlanCheck{both})[0]; rec.Verdict != NoEvidence {
		t.Errorf("a path without a release: %s", rec)
	}
}

// The known conditions are those of this tree, no more and no fewer.
func TestPlanConditionsAreThoseOfTheTool(t *testing.T) {
	var got []string
	for _, m := range regexp.MustCompile(`cond\("([a-z_]+)"`).FindAllStringSubmatch(read(t, "../../check/check.go"), -1) {
		got = appendNew(got, m[1])
	}
	if !slices.Equal(got, planConditions) {
		t.Errorf("internal/check has %q, the harness knows %q", got, planConditions)
	}
}

// What a plan check accepts stands in the expectations, and a decline only
// beside a control that is not declined.
func TestPlanChecksSayWhatTheyAccept(t *testing.T) {
	e, err := LoadExpectations(module())
	if err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(ps []PlanCheck){
		"nothing accepted":          func(ps []PlanCheck) { ps[0].Acceptable = nil },
		"only a decline":            func(ps []PlanCheck) { ps[1].Acceptable = []string{Declined} },
		"an unknown word":           func(ps []PlanCheck) { ps[1].Acceptable = []string{Unchanged, "skipped"} },
		"a control may be declined": func(ps []PlanCheck) { ps[0].Acceptable = []string{Unchanged, Declined} },
		"no control":                func(ps []PlanCheck) { ps[0].PositiveControl = false },
		"no path":                   func(ps []PlanCheck) { ps[0].Paths = nil },
	} {
		x := *e
		x.PlanChecks = slices.Clone(e.PlanChecks)
		change(x.PlanChecks)
		if x.validate(module()) == nil {
			t.Errorf("%s: not noticed", name)
		}
	}
	if len(e.PlanChecks) != 2 || !e.PlanChecks[0].PositiveControl || !slices.Contains(e.PlanChecks[1].Acceptable, Declined) {
		t.Errorf("the checks are not as this test reads them: %+v", e.PlanChecks)
	}
	fast := Fast{mainCorpus: {"cf_release_branch": "defect F120-4"}}
	const want = "cf_release_single is the positive control of the plan checks"
	if got := fast.Problems(mainCorpus, e, nil); !slices.Contains(got, want) {
		t.Errorf("a fast subset without the control: %q", got)
	}
}

// Every directory beside the programs is accounted for, whatever it holds.
func TestEveryDirectoryIsAccountedFor(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"a_safe/main.go", "new_safe/prog.go", "deep_safe/cmd/main.go", "help/h.go", "empty_safe/x/y.txt", "mods/m/go.mod", "mods/loose.go", "mods/other/go.mod", "setup.sh"} {
		if err := errors.Join(os.MkdirAll(filepath.Join(dir, filepath.Dir(f)), 0o755), os.WriteFile(filepath.Join(dir, f), nil, 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	e := &Expectations{Cases: []Case{{ID: "a_safe"}, {ID: "m_safe", Module: "mods/m"}}, Helpers: map[string]string{"help": "why"}}
	got, err := Strays(dir, e)
	if want := []string{"deep_safe", "empty_safe", "mods/loose.go", "mods/other", "new_safe"}; err != nil || !slices.Equal(got, want) {
		t.Errorf("got %q, %v, want %q", got, err, want)
	}
}

// A case may not keep accepting a gap that has closed.
func TestAClosedGapIsReported(t *testing.T) {
	r, cs := stubRunner(t, "calls_carried_retain")
	marked := cs[0]
	marked.AcceptUnmentioned = "why"
	stubReuse(t, r, "", reuseJSON("", "not_run"))
	silent := judged(r, Tools[0], marked)
	stubReuse(t, r, "", reuseJSON("", "not_run", `{"position":"calls_carried_retain/main.go:25:12","transformed":false,"reason":"kept"}`))
	listed := judged(r, Tools[0], marked)
	if got := ClosedGaps([]Case{marked}, silent); len(got) != 0 {
		t.Errorf("the gap is open: %q", got)
	}
	if got := ClosedGaps([]Case{marked}, slices.Concat(silent, listed)); len(got) != 1 || !strings.Contains(got[0], "take accept_unmentioned out") {
		t.Errorf("the gap has closed: %q", got)
	}
	if got := ClosedGaps(cs, listed); len(got) != 0 {
		t.Errorf("a case without the marker: %q", got)
	}
}

// An entry that is added, dropped or changed shows in the pins, and retiring one
// takes its line along.
func TestKnownEntriesArePinned(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(goMod), 0o600); err != nil {
		t.Fatal(err)
	}
	k := Known{Case: "x", Kind: "rewrite", Tools: Tools, Flags: []string{"", "-typed"}, Status: Violation, Verdict: Discrepant, Detail: "d", Observed: json.RawMessage(`{"a": 1}`), Report: "B172-0"}
	pins := func(known ...Known) []string {
		p, err := Pins(dir, &Expectations{}, nil, known, nil)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	was := pins(k)
	for name, change := range map[string]func(*Known){
		"case":     func(k *Known) { k.Case = "y" },
		"kind":     func(k *Known) { k.Kind = "native" },
		"tools":    func(k *Known) { k.Tools = Tools[:1] },
		"flags":    func(k *Known) { k.Flags = []string{""} },
		"status":   func(k *Known) { k.Status = InfraFail },
		"verdict":  func(k *Known) { k.Verdict = NoEvidence },
		"detail":   func(k *Known) { k.Detail = "e" },
		"observed": func(k *Known) { k.Observed = json.RawMessage(`{"a": 2}`) },
		"report":   func(k *Known) { k.Report = "B172-1" },
	} {
		x := k
		change(&x)
		if len(PinChanges(was, pins(x))) != 2 {
			t.Errorf("a change of the %s does not show", name)
		}
	}
	other := k
	other.Case = "y"
	if len(PinChanges(was, pins(k, other))) != 1 || len(PinChanges(was, pins())) != 1 {
		t.Error("an entry more or less does not show")
	}
	same := k
	same.Observed = json.RawMessage("{\n \"a\":1}")
	if d := PinChanges(was, pins(same)); len(d) != 0 {
		t.Errorf("the layout of the text is no change: %q", d)
	}
	path := filepath.Join(dir, "pins.txt")
	if err := os.WriteFile(path, []byte(strings.Join(pins(k, other), "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Unpin(path, []Known{other}); err != nil || read(t, path) != strings.Join(was, "\n")+"\n" {
		t.Errorf("%v, got\n%s", err, read(t, path))
	}
}

// On another tree every result on record fails like a new one, so the text says
// which it is.
func TestAFailureSaysWhetherItIsOnRecord(t *testing.T) {
	k := Known{corpus: "c", Case: "x", Kind: "rewrite", Tools: Tools[:1], Flags: []string{""}, Status: Violation, Verdict: Discrepant, Detail: "d", Observed: json.RawMessage(`null`), Report: "docs/B172-0"}
	rec := Record{Corpus: "c", Case: "x", Kind: "rewrite", Tool: Tools[0], ExecutionStatus: Violation, Verdict: Discrepant, Detail: "d"}
	differs, other := rec, rec
	differs.Detail = "e"
	other.Tool = Tools[1]
	for want, r := range map[string]Record{"as on record, B172-0": rec, "NEW, not as on record in B172-0": differs, "NEW": other} {
		if got := Standing([]Known{k}, r); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	was := mergeKnown
	defer func() { mergeKnown = was }()
	mergeKnown = append(slices.Clone(was), k)
	open := strings.Join(openRecords([]Record{rec, differs, other}), "\n")
	if strings.Count(open, "(as on record, B172-0): c/x") != 1 || strings.Count(open, "(NEW") != 2 {
		t.Errorf("announced as\n%s", open)
	}
}
