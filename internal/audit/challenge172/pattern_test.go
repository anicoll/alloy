package challenge172

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The test below covers what testdata/challenge172_cells needs. As in
// checker_test.go, shell scripts stand in for the tools.

// A package pattern runs every test below it: stock Go must pass one, the
// expected output is empty, and a failure in any package is a violation.
func TestAPackagePatternIsJudgedByTheTestsBelowIt(t *testing.T) {
	const test = "package lib\n\nimport \"testing\"\n\nfunc TestRows(t *testing.T) {\n\tif got := string(Keep([]int{2, 1})[0][:1]); got != \"a\" {\n\t\tt.Fatalf(\"got %s, want a\", got)\n\t}\n}\n"
	lib := fmt.Sprintf(keepLoop, "lib")
	c := Case{ID: "p_retain", Family: "f", Strategy: "bytes", Patterns: []string{"./..."}, Site: "p_retain/low/lib.go:5:8", Semantic: "must_retain", Acceptable: []string{Declined},
		Module: "p_retain", Test: &TestSpec{text: "./..."}, IfReused: []byte(`"got b, want a"`)}
	r := tempCorpus(t, map[string]string{"go.mod": goMod, "p_retain/go.mod": "module example.com/temp/p\n\ngo 1.27\n", "p_retain/top.go": "package top\n", "p_retain/low/lib.go": lib, "p_retain/low/lib_test.go": test}, c)
	if err := c.Test.means(testIsPackagePattern, r.Module, c); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"./none", "./none/...", "./../..."} {
		if err := (&TestSpec{text: text}).means(testIsPackagePattern, r.Module, c); err == nil || !strings.Contains(err.Error(), "names no directory") {
			t.Errorf("%s: %v", text, err)
		}
	}
	const no, yes = `{"position":"low/lib.go:5:12","transformed":false,"reason":"kept"}`, `{"position":"low/lib.go:5:12","transformed":true}`
	stubReuse(t, r, "", reuseJSON("", "not_run", no))
	if rec := judged(r, TestTools[0], c)[0]; rec.ExecutionStatus != Declined || !rec.Clean() {
		t.Errorf("a decline: %s", rec)
	}
	stubReuse(t, r, "", reuseJSON(overlayOf(t, filepath.Join(r.Module, "p_retain/low/lib.go"), reusing(lib)), "ok", yes))
	if rec := judged(r, TestTools[0], c)[0]; rec.ExecutionStatus != Violation || !strings.Contains(rec.Detail, "exit status 1, stock 0") || !strings.Contains(rec.Detail, "got b, want a") {
		t.Errorf("a wrong rewrite: %s", rec)
	}
	f, err := r.Mechanical(c)
	if err != nil {
		t.Fatal(err)
	}
	if rec := r.Inject(&Faults{Faults: []Fault{f}})[0]; faultProblem(rec) != "" || !rec.AsRecorded {
		t.Errorf("a wrong reuse: %s", rec)
	}
	// A wrong output that nobody recorded is a violation all the same.
	r.Exp.Cases[0].IfReused = []byte(`"got c, want a"`)
	if rec := r.Inject(&Faults{Faults: []Fault{f}})[0]; faultProblem(rec) != "" || rec.AsRecorded {
		t.Errorf("another wrong output: %s", rec)
	}

	path := filepath.Join(r.Module, "p_retain/low/lib_test.go")
	for name, text := range map[string]string{"does not pass": strings.Replace(test, `!= "a"`, `== "a"`, 1), "runs no test": strings.Replace(test, "TestRows", "testRows", 1)} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		stubReuse(t, r, "", reuseJSON("", "not_run", no))
		if rec := judged(r, TestTools[0], c)[0]; rec.ExecutionStatus != InfraFail || !strings.Contains(rec.Detail, name) {
			t.Errorf("a stock test that %s: %s", name, rec)
		}
	}
}
