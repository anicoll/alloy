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
		{"renamed releases", report(strings.Replace(site, `"releases"`, `"deaths"`, 1)), 0, Declined},
		{"renamed decision", report(strings.Replace(site, `"decision"`, `"verdict"`, 1)), 0, InfraFail},
		{"renamed function", report(strings.Replace(site, `"function"`, `"in"`, 1)), 0, InfraFail},
		{"renamed position of a release", report(strings.Replace(site, `"position":"cf_release_single/main.go:7:12"`, `"at":"x"`, 1)), 0, InfraFail},
		{"no release on a path", report(strings.Replace(site, "x.finish", "x.other", 1)), 0, Unchanged},
	} {
		r.golife = script(t, fmt.Sprintf("echo '%s'\nexit %d\n", tc.report, tc.exit))
		rec := r.Plans([]PlanCheck{check})[0]
		if tc.status == "" {
			if !rec.Clean() {
				t.Errorf("%s: %s", tc.name, rec)
			}
		} else if rec.ExecutionStatus != tc.status || rec.Verdict != NoEvidence {
			t.Errorf("%s: want %s without evidence, got %s", tc.name, tc.status, rec)
		}
	}
}
