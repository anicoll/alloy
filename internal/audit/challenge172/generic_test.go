package challenge172

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The tests below cover what testdata/challenge172_generic needs. As in
// checker_test.go, shell scripts stand in for the tools.

const (
	keepLoop   = "package %s\n\nfunc Keep(sizes []int) (out [][]byte) {\n\tfor i, n := range sizes {\n\t\tb := make([]byte, n)\n\t\tb[0] = byte('a' + i)\n\t\tout = append(out, b)\n\t}\n\treturn out\n}\n"
	keepMake   = "\t\tb := make([]byte, n)\n"
	keepReused = "\t\tb := old[:n]\n\t\tclear(b)\n"
)

// reusing is keepLoop with one buffer for all rounds.
func reusing(src string) string {
	return strings.Replace(strings.Replace(src, keepMake, keepReused, 1), "\tfor i, n", "\told := make([]byte, 9)\n\tfor i, n", 1)
}

func eachOwn(c Case) []string { return c.Flags }

// A case that names one test is judged by the marked lines this test prints,
// also when the test itself does not fail.
func TestANamedTestIsJudgedByWhatItPrints(t *testing.T) {
	lib := fmt.Sprintf(keepLoop, "lib")
	const test = "package lib\n\nimport (\n\t\"fmt\"\n\t\"testing\"\n)\n\nfunc TestKeep(t *testing.T) {\n\tfor _, b := range Keep([]int{2, 1}) {\n\t\tfmt.Println(\"gx:\", string(b[:1]))\n\t}\n}\n\nfunc TestOther(t *testing.T) { t.Fatal(\"not asked for\") }\n"
	c := Case{ID: "k_retain", Family: "f", Strategy: "bytes", Patterns: []string{"."}, Site: "k_retain/lib.go:5:8", Semantic: "must_retain", Acceptable: []string{Declined},
		Module: "k_retain", Test: &TestSpec{text: "TestKeep"}, Expected: Behaviour{Stdout: "gx: a\ngx: b\n"}}
	if err := c.Test.means(testIsName, "", c); err != nil {
		t.Fatal(err)
	}
	r := tempCorpus(t, map[string]string{"go.mod": goMod, "k_retain/go.mod": "module example.com/temp/k\n\ngo 1.27\n", "k_retain/lib.go": lib, "k_retain/lib_test.go": test}, c)
	reused := overlayOf(t, filepath.Join(r.Module, "k_retain/lib.go"), reusing(lib))
	const no = `{"position":"lib.go:5:12","transformed":false,"reason":"kept"}`
	const yes = `{"position":"lib.go:5:12","transformed":true}`
	r.alloy = script(t, `case $1 in
analyse) echo '{"tool":"alloy","patterns":["."],"summary":{"proposed":0,"declined":1,"files_changed":0},"sites":[`+strings.Replace(no, "transformed", "proposed", 1)+`],"files":[]}';;
test) while [ "$1" != -- ]; do shift; done; shift; exec go test "$@";;
*) exit 9;;
esac
`)
	stubReuse(t, r, "", reuseJSON("", "not_run", no))
	recs := r.Rewrites([]Case{c}, "stub", false, eachOwn)
	if len(recs) != 2 || recs[0].Tool != TestTools[0] || recs[1].Tool != TestTools[1] {
		t.Fatalf("want one record of each test tool, got %v", recs)
	}
	for _, rec := range recs {
		if rec.ExecutionStatus != Declined || !rec.Clean() {
			t.Errorf("a decline: %s", rec)
		}
	}
	stubReuse(t, r, "", reuseJSON(reused, "ok", yes))
	if rec := judged(r, TestTools[0], c)[0]; rec.ExecutionStatus != Violation || !strings.Contains(rec.Detail, `gx: b\ngx: b`) {
		t.Errorf("a passing test that prints something else: %s", rec)
	}
	c.Expected.Stdout = "gx: a\n"
	if rec := judged(r, TestTools[0], c)[0]; rec.ExecutionStatus != InfraFail || !strings.Contains(rec.Detail, "no longer behaves as recorded") {
		t.Errorf("a stock test that prints something else: %s", rec)
	}
}

// A case with run is a package that is rewritten alone, and shown by a program
// the tools are not asked about.
func TestALibraryIsShownByItsImporter(t *testing.T) {
	lib := fmt.Sprintf(keepLoop, "lib")
	c := Case{ID: "u_retain", Family: "f", Strategy: "bytes", Patterns: []string{"./u_retain/lib"}, Run: "./u_retain", Site: "u_retain/lib/lib.go:5:8", Semantic: "must_retain", Acceptable: []string{Declined},
		Expected: Behaviour{Stdout: "a\nb\n"}}
	r := tempCorpus(t, map[string]string{"go.mod": goMod, "u_retain/lib/lib.go": lib,
		"u_retain/main.go": "package main\n\nimport (\n\t\"fmt\"\n\n\t\"example.com/temp/u_retain/lib\"\n)\n\nfunc main() {\n\tfor _, b := range lib.Keep([]int{2, 1}) {\n\t\tfmt.Println(string(b[:1]))\n\t}\n}\n"}, c)
	const yes = `{"position":"u_retain/lib/lib.go:5:12","transformed":true}`
	no := strings.Replace(yes, "true", `false,"reason":"kept"`, 1)
	analyse := func(site string, shown func(string) string) {
		files := "[]"
		if shown != nil {
			path, after := filepath.Join(r.Module, "u_retain/lib/lib.go"), filepath.Join(t.TempDir(), "after.go")
			if err := os.WriteFile(after, []byte(shown(lib)), 0o600); err != nil {
				t.Fatal(err)
			}
			data, err := json.Marshal([]map[string]string{{"path": path, "diff": run(r.Work, testTimeout, nil, "diff", "-u", path, after).stdout}})
			if err != nil {
				t.Fatal(err)
			}
			files = string(data)
		}
		n := strings.Count(files, `"path"`)
		r.alloy = script(t, fmt.Sprintf("[ \"$1\" = analyse ] || exit 9\ncat <<'END'\n"+`{"tool":"alloy","patterns":["./u_retain/lib"],"summary":{"proposed":%d,"declined":%d,"files_changed":%d},"sites":[%s],"files":%s}`+"\nEND\n", n, 1-n, n, site, files))
	}
	proposed := func(site string) string { return strings.Replace(site, "transformed", "proposed", 1) }

	analyse(proposed(no), nil)
	stubReuse(t, r, "", reuseJSON("", "not_run", no))
	recs := r.Rewrites([]Case{c}, "stub", false, eachOwn)
	if len(recs) != 2 || recs[0].Tool != RunTools[0] || recs[1].Tool != RunTools[1] {
		t.Fatalf("want one record of each tool, got %v", recs)
	}
	for _, rec := range recs {
		if rec.ExecutionStatus != Declined || !rec.Clean() {
			t.Errorf("a decline: %s", rec)
		}
	}
	analyse(proposed(yes), reusing)
	stubReuse(t, r, "", reuseJSON(overlayOf(t, filepath.Join(r.Module, "u_retain/lib/lib.go"), reusing(lib)), "ok", yes))
	for _, rec := range r.Rewrites([]Case{c}, "stub", false, eachOwn) {
		if rec.ExecutionStatus != Violation || !strings.Contains(rec.Detail, `stdout "b\nb\n"`) {
			t.Errorf("a wrong rewrite of the library: %s", rec)
		}
	}
}

// Slot programs switch each other off when they are loaded together, so those
// of the generic directory each get an invocation of their own.
func TestSlotProgramsOfTheGenericRootRunAlone(t *testing.T) {
	r, cs := stubRunner(t, "calls_direct_safe", "calls_dup_safe", "calls_carried_retain")
	cs[1].Strategy, cs[2].Strategy = "slots", "slots"
	log := filepath.Join(t.TempDir(), "log")
	r.golife = script(t, `echo "$@" >>`+log+"\nexit 1\n")
	r.alloy = r.golife
	calls := func() (alone int) {
		_ = os.Remove(log)
		// Without the first program nothing fails for a reason of its own.
		r.Rewrites(cs, "stub", false, eachOwn)
		for _, l := range strings.Split(read(t, log), "\n") {
			if strings.Contains(l, "calls_dup_safe") != strings.Contains(l, "calls_carried_retain") && !strings.Contains(l, "calls_direct_safe") {
				alone++
			}
		}
		if first, _, _ := strings.Cut(read(t, log), "\n"); strings.Contains(first, "calls_dup_safe") && strings.Contains(first, "calls_carried_retain") {
			return -1
		}
		return alone
	}
	if n := calls(); n != -1 {
		t.Errorf("slot programs of another directory share their first invocation, got %d", n)
	}
	r.Corpus = "challenge172_generic"
	if n := calls(); n != 4 {
		t.Errorf("got %d invocations for one slot program, want 2 programs with 2 tools", n)
	}
}

// Two crashes at one place read the same, whatever the addresses are.
func TestACrashIsDescribedTheSameInEveryRun(t *testing.T) {
	trace := func(goroot, addr string) result {
		return result{err: fmt.Errorf("exit status 2"), stderr: "note\npanic: " + goroot + "/src/go/types/gcsizes.go:54: assertion failed\n\tpanic: again\n\ngoroutine 1 [running]:\ngo/types.assert(0x" + addr + "?)\n\t" + goroot + "/src/go/types/errors.go:26 +0x54\n" +
			"example.com/tool/internal/reuse.(*analyzer).typedSites(0x" + addr + ", {0x0, ...})\n\t/src/typed.go:232 +0x2e56\nmain.main()\n"}
	}
	got := trace("/usr/local/go", "e0").explain()
	if want := "exit status 2: crashed with panic: go/types/gcsizes.go:54: assertion failed, in example.com/tool/internal/reuse.(*analyzer).typedSites"; got != want {
		t.Errorf("got %q", got)
	}
	if other := trace("/opt/go", "1def").explain(); other != got {
		t.Errorf("two runs give %q and %q", got, other)
	}
	if plain := (result{err: fmt.Errorf("exit status 1"), stderr: "x.go:1: a panic: b\n"}).explain(); plain != "exit status 1: x.go:1: a panic: b" {
		t.Errorf("no crash: %q", plain)
	}
}
