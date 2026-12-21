package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/anicoll/alloy/internal/testexec"
)

var (
	alloyBinOnce sync.Once
	alloyBinPath string
	alloyBinErr  error
)

func buildAlloy(t *testing.T) string {
	t.Helper()
	alloyBinOnce.Do(func() {
		dir, err := os.MkdirTemp("", "alloy-testbin-*")
		if err != nil {
			alloyBinErr = err
			return
		}
		alloyBinPath = filepath.Join(dir, "alloy")
		cmd := testexec.Command("go", "build", "-o", alloyBinPath, ".")
		if out, err := cmd.CombinedOutput(); err != nil {
			alloyBinErr = fmt.Errorf("build alloy: %v\n%s", err, out)
		}
	})
	if alloyBinErr != nil {
		t.Fatal(alloyBinErr)
	}
	return alloyBinPath
}

// runAlloy runs alloy in dir with extra env and returns stdout, stderr, code.
func runAlloy(t *testing.T, dir string, env []string, args ...string) (string, string, int) {
	t.Helper()
	cmd := testexec.Command(buildAlloy(t), args...)
	cmd.Dir = dir
	if env != nil {
		cmd.Env = env
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	code := 0
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			code = ee.ExitCode()
		} else {
			t.Fatalf("run alloy %v: %v", args, err)
		}
	}
	return stdout.String(), stderr.String(), code
}

const eligibleMain = `package main

import "fmt"

func consume(b []byte) int {
	s := 0
	for _, c := range b {
		s += int(c)
	}
	return s
}

func process(msgs [][]byte) int {
	total := 0
	for _, m := range msgs {
		buf := make([]byte, len(m))
		copy(buf, m)
		total += consume(buf)
	}
	return total
}

func main() {
	msgs := [][]byte{[]byte("hello"), []byte("world!"), []byte("")}
	fmt.Println(process(msgs))
}
`

const aliasMain = `package main

import "fmt"

var sink []byte

func process(msgs [][]byte) int {
	total := 0
	for _, m := range msgs {
		buf := make([]byte, len(m))
		copy(buf, m)
		sink = buf // surviving alias: escapes the iteration to a global
		total += len(sink)
	}
	return total
}

func main() {
	fmt.Println(process([][]byte{[]byte("hello"), []byte("world!")}))
}
`

const noopMain = `package main

import "fmt"

func main() {
	b := make([]byte, 3)
	b[0] = 7
	fmt.Println(b[0] + b[1] + b[2])
}
`

func writeModule(t *testing.T, mainSrc string, extra map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"go.mod":  "module example.com/fixture\n\ngo 1.23\n",
		"main.go": mainSrc,
	}
	for k, v := range extra {
		files[k] = v
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func snapshotTree(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(b)
		out[path] = hex.EncodeToString(sum[:])
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func assertTreeUnchanged(t *testing.T, before, after map[string]string) {
	t.Helper()
	if len(before) != len(after) {
		t.Fatalf("tree file set changed:\nbefore %v\nafter  %v", before, after)
	}
	for k, v := range before {
		if after[k] != v {
			t.Errorf("file %s changed", k)
		}
	}
}

func stockOutput(t *testing.T, dir string) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "prog")
	cmd := testexec.Command("go", "build", "-o", bin, ".")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("stock build: %v\n%s", err, out)
	}
	b, err := testexec.Command(bin).CombinedOutput()
	if err != nil {
		t.Fatalf("stock run: %v\n%s", err, b)
	}
	return string(b)
}

func analyseJSON(t *testing.T, dir string, extraEnv []string, args ...string) analyseReport {
	t.Helper()
	stdout, stderr, code := runAlloy(t, dir, extraEnv, append([]string{"analyse", "-format=json"}, args...)...)
	if code != 0 {
		t.Fatalf("alloy analyse exit=%d stderr=%s stdout=%s", code, stderr, stdout)
	}
	var rep analyseReport
	if err := json.Unmarshal([]byte(stdout), &rep); err != nil {
		t.Fatalf("%v\n%s", err, stdout)
	}
	return rep
}

// Issue #131 stage 5: an eligible buffer is proposed with its exact site
// ID, diff and no assumption; analyse/diff leave the tree untouched.
func TestAnalyseEligibleBuffer(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	dir := writeModule(t, eligibleMain, nil)
	before := snapshotTree(t, dir)

	rep := analyseJSON(t, dir, nil, ".")
	var found *previewSite
	for i := range rep.Sites {
		if rep.Sites[i].Function == "process" {
			found = &rep.Sites[i]
		}
	}
	if found == nil {
		t.Fatalf("no site for process in %+v", rep.Sites)
	}
	if !found.Proposed {
		t.Fatalf("eligible buffer must be proposed: %+v", found)
	}
	if found.SiteID == "" || !strings.Contains(found.SiteID, "#alloc") || !strings.Contains(found.SiteID, found.Position) {
		t.Errorf("site_id must be the exact plan allocation ID containing the position, got %q", found.SiteID)
	}
	if found.Assumption != "" {
		t.Errorf("eligible unconditional site must carry no assumption, got %q", found.Assumption)
	}
	if rep.Summary.Proposed < 1 || len(rep.Files) != 1 {
		t.Fatalf("summary/files wrong: %+v files=%d", rep.Summary, len(rep.Files))
	}
	d := rep.Files[0].Diff
	if !strings.Contains(d, "alloyReuseStorage") || !strings.Contains(d, "@@ -") || !strings.HasPrefix(d, "--- ") {
		t.Errorf("diff does not show the proposed rewrite:\n%s", d)
	}

	stdout, stderr, code := runAlloy(t, dir, nil, "diff", ".")
	if code != 0 {
		t.Fatalf("diff exit=%d stderr=%s", code, stderr)
	}
	if !strings.Contains(stdout, "@@ -") || !strings.Contains(stdout, "+") {
		t.Errorf("diff output missing hunks:\n%s", stdout)
	}
	assertTreeUnchanged(t, before, snapshotTree(t, dir))
}

// Issue #131 stage 5: a surviving alias is declined with a reason and the
// build stays stock.
func TestSurvivingAliasDeclined(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	dir := writeModule(t, aliasMain, nil)
	before := snapshotTree(t, dir)
	rep := analyseJSON(t, dir, nil, ".")
	var found *previewSite
	for i := range rep.Sites {
		if rep.Sites[i].Function == "process" {
			found = &rep.Sites[i]
		}
	}
	if found == nil || found.Proposed || found.Reason == "" {
		t.Fatalf("surviving-alias site must be declined with a reason: %+v", rep.Sites)
	}
	out := filepath.Join(t.TempDir(), "prog")
	stdout, stderr, code := runAlloy(t, dir, nil, "build", "-optimise", "-o", out, ".")
	if code != 0 {
		t.Fatalf("build exit=%d stderr=%s stdout=%s", code, stderr, stdout)
	}
	if !strings.Contains(stderr, "stock") {
		t.Errorf("zero-eligible build must be reported as stock, stderr=%s", stderr)
	}
	b, err := testexec.Command(out).CombinedOutput()
	if err != nil || string(b) != stockOutput(t, dir) {
		t.Errorf("stock alloy output differs: %q vs stock %q (err %v)", b, stockOutput(t, dir), err)
	}
	assertTreeUnchanged(t, before, snapshotTree(t, dir))
}

// Issue #131 stages 2/5: optimised build/test produce the stock program's
// observable output; without -optimise the tool is a stock passthrough.
func TestBuildAndTestOptimiseMatchStock(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	dir := writeModule(t, eligibleMain, map[string]string{
		"main_test.go": "package main\n\nimport \"testing\"\n\nfunc TestProcess(t *testing.T) {\n\tif got := process([][]byte{[]byte(\"ab\")}); got != 195 {\n\t\tt.Fatalf(\"got %d\", got)\n\t}\n}\n",
	})
	before := snapshotTree(t, dir)
	want := stockOutput(t, dir)

	// Stock passthrough (no -optimise): reported, and runs.
	stockBin := filepath.Join(t.TempDir(), "stock")
	_, stderr, code := runAlloy(t, dir, nil, "build", "-o", stockBin, ".")
	if code != 0 || !strings.Contains(stderr, "stock go build") {
		t.Fatalf("stock passthrough exit=%d stderr=%s", code, stderr)
	}

	optBin := filepath.Join(t.TempDir(), "opt")
	stdout, stderr, code := runAlloy(t, dir, nil, "build", "-optimise", "-o", optBin, ".")
	if code != 0 {
		t.Fatalf("optimised build exit=%d stderr=%s stdout=%s", code, stderr, stdout)
	}
	b, err := testexec.Command(optBin).CombinedOutput()
	if err != nil || string(b) != want {
		t.Errorf("optimised output %q != stock %q (err %v)", b, want, err)
	}

	stdout, stderr, code = runAlloy(t, dir, nil, "test", "-optimise", ".")
	if code != 0 || !strings.Contains(stdout+stderr, "ok") {
		t.Fatalf("optimised test exit=%d\nstderr=%s\nstdout=%s", code, stderr, stdout)
	}
	assertTreeUnchanged(t, before, snapshotTree(t, dir))
}

// Issue #131 stage 5: zero eligible sites are reported as a stock build.
func TestNoOpBuildReportsStock(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	dir := writeModule(t, noopMain, nil)
	out := filepath.Join(t.TempDir(), "prog")
	_, stderr, code := runAlloy(t, dir, nil, "build", "-optimise", "-o", out, ".")
	if code != 0 {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
	if !strings.Contains(stderr, "0 eligible sites") || !strings.Contains(stderr, "stock") {
		t.Errorf("expected stock no-op report, stderr=%s", stderr)
	}
	stdout, _, code := runAlloy(t, dir, nil, "diff", ".")
	if code != 0 || !strings.Contains(stdout, "no proposed changes") {
		t.Errorf("diff on no-op module: exit=%d stdout=%s", code, stdout)
	}
}

// Issue #131 stage 5: mismatched tags are refused, with no fallback build.
func TestMismatchedTagsRefused(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	dir := writeModule(t, eligibleMain, nil)
	out := filepath.Join(t.TempDir(), "prog")
	_, stderr, code := runAlloy(t, dir, nil, "build", "-optimise", "-tags=a", "--", "-tags=b", "-o", out, ".")
	if code == 0 {
		t.Fatalf("mismatched tags must fail, stderr=%s", stderr)
	}
	if !strings.Contains(stderr, "mismatch") || !strings.Contains(stderr, "no stock fallback") {
		t.Errorf("expected fingerprint mismatch refusal, stderr=%s", stderr)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Errorf("no binary may be produced on fingerprint mismatch (stat err=%v)", err)
	}
}

// Issue #131 stages 3/5: a toolchain mismatch between analysis and the go
// tool is caught by fingerprint comparison (fake go shim via PATH).
func TestToolchainMismatchRefused(t *testing.T) {
	if testing.Short() || runtime.GOOS == "windows" {
		t.Skip("builds and runs programs (unix shim)")
	}
	dir := writeModule(t, eligibleMain, nil)
	realGo, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	shimDir := t.TempDir()
	shim := "#!/bin/sh\nif [ \"$1\" = \"version\" ]; then echo \"go version go9.9.9-fake linux/amd64\"; exit 0; fi\nexec \"" + realGo + "\" \"$@\"\n"
	if err := os.WriteFile(filepath.Join(shimDir, "go"), []byte(shim), 0o755); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "prog")
	env := append(os.Environ(), "PATH="+shimDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	_, stderr, code := runAlloy(t, dir, env, "build", "-optimise", "-o", out, ".")
	if code == 0 {
		t.Fatalf("toolchain mismatch must fail, stderr=%s", stderr)
	}
	if !strings.Contains(stderr, "toolchain:") {
		t.Errorf("expected toolchain mismatch report, stderr=%s", stderr)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Errorf("no binary may be produced on toolchain mismatch (stat err=%v)", err)
	}
}

// Issue #131 stage 5: failing tests propagate; the failed optimised run is
// never retried as a successful stock run, and its temp dir is cleaned up.
func TestFailingTestPropagatesAndCleansUp(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	dir := writeModule(t, eligibleMain, map[string]string{
		"main_test.go": "package main\n\nimport \"testing\"\n\nfunc TestBoom(t *testing.T) { t.Fatal(\"boom\") }\n",
	})
	tmp := t.TempDir()
	env := append(os.Environ(), "TMPDIR="+tmp)
	stdout, stderr, code := runAlloy(t, dir, env, "test", "-optimise", ".")
	if code == 0 {
		t.Fatalf("failing test must exit nonzero; stdout=%s stderr=%s", stdout, stderr)
	}
	if !strings.Contains(stderr, "not retrying") {
		t.Errorf("failure must report no stock retry, stderr=%s", stderr)
	}
	leftovers, _ := filepath.Glob(filepath.Join(tmp, "alloy-*"))
	if len(leftovers) != 0 {
		t.Errorf("temp dirs left behind after failure: %v", leftovers)
	}
}

// Issue #131 stages 2/5: a user-supplied (even malformed) overlay is
// rejected before the go tool runs; alloy's own overlay writer validates.
func TestConflictingOverlayRejected(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	dir := writeModule(t, eligibleMain, nil)
	bad := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(bad, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, stderr, code := runAlloy(t, dir, nil, "build", "-optimise", "-overlay="+bad, ".")
	if code == 0 || !strings.Contains(stderr, "conflicting overlay") {
		t.Fatalf("user overlay must be rejected: exit=%d stderr=%s", code, stderr)
	}
	_, stderr, code = runAlloy(t, dir, nil, "test", "-optimise", "-overlay="+bad, ".")
	if code == 0 || !strings.Contains(stderr, "conflicting overlay") {
		t.Fatalf("user overlay must be rejected for test: exit=%d stderr=%s", code, stderr)
	}
	if err := validateOverlay(bad); err == nil {
		t.Error("validateOverlay must reject malformed JSON")
	}
}

// Issue #131 stage 3: concurrent invocations are isolated (distinct temp
// dirs, both succeed) and clean up after themselves.
func TestConcurrentBuildsIsolated(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	dir := writeModule(t, eligibleMain, nil)
	tmp := t.TempDir()
	env := append(os.Environ(), "TMPDIR="+tmp)
	bin := buildAlloy(t)
	before := snapshotTree(t, dir)
	var wg sync.WaitGroup
	errs := make([]error, 2)
	outs := []string{filepath.Join(t.TempDir(), "a"), filepath.Join(t.TempDir(), "b")}
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			cmd := testexec.Command(bin, "build", "-optimise", "-o", outs[i], ".")
			cmd.Dir = dir
			cmd.Env = env
			if b, err := cmd.CombinedOutput(); err != nil {
				errs[i] = fmt.Errorf("%v\n%s", err, b)
			}
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("concurrent build %d: %v", i, err)
		}
	}
	got := []string{}
	for _, p := range outs {
		b, err := testexec.Command(p).CombinedOutput()
		if err != nil {
			t.Fatalf("run %s: %v", p, err)
		}
		got = append(got, string(b))
	}
	if len(got) == 2 && got[0] != got[1] {
		t.Errorf("concurrent outputs differ: %q vs %q", got[0], got[1])
	}
	leftovers, _ := filepath.Glob(filepath.Join(tmp, "alloy-*"))
	if len(leftovers) != 0 {
		t.Errorf("temp dirs left behind: %v", leftovers)
	}
	assertTreeUnchanged(t, before, snapshotTree(t, dir))
}

// Issue #131 stage 5: preview commands do not populate the module cache.
func TestPreviewLeavesModuleCacheAlone(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	dir := writeModule(t, eligibleMain, nil)
	before := snapshotTree(t, dir)
	modCache := filepath.Join(t.TempDir(), "modcache")
	env := append(os.Environ(), "GOMODCACHE="+modCache, "GOPROXY=off", "GOFLAGS=")
	_ = analyseJSON(t, dir, env, ".")
	_, stderr, code := runAlloy(t, dir, env, "diff", ".")
	if code != 0 {
		t.Fatalf("diff exit=%d stderr=%s", code, stderr)
	}
	entries, _ := filepath.Glob(filepath.Join(modCache, "*"))
	if len(entries) != 0 {
		t.Errorf("preview populated the module cache: %v", entries)
	}
	assertTreeUnchanged(t, before, snapshotTree(t, dir))
}

const trustIOConcreteMain = `package main

import (
	"bytes"
	"fmt"
)

// sink is a concrete writer; a bytes.Buffer copies what it is given.
func emit(w *bytes.Buffer, msgs []string) {
	for _, m := range msgs {
		buf := make([]byte, len(m))
		copy(buf, m)
		w.Write(buf)
	}
}

func main() {
	var w bytes.Buffer
	emit(&w, []string{"aa", "bb", "cc"})
	fmt.Println(w.String())
}
`

// Independent-test defect D1 (#120 report): -trust-io-contract through the
// CLI must yield a named conditional site where the plan and the loop
// re-entry proof both pass (a concrete *bytes.Buffer writer). Without the
// flag the same site declines naming io_no_retain. (Interface-method io
// calls still decline retained_across_unproven_call: accepting the
// assumption does not waive the re-entry proof; see docs/alloy-cli.md.)
func TestAnalyseTrustIOConditional(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	dir := writeModule(t, trustIOConcreteMain, nil)

	rep := analyseJSON(t, dir, nil, ".")
	var found *previewSite
	for i := range rep.Sites {
		if rep.Sites[i].Function == "emit" {
			found = &rep.Sites[i]
		}
	}
	if found == nil || found.Proposed || !strings.Contains(found.Reason, "io_no_retain") {
		t.Fatalf("default must decline naming io_no_retain: %+v", rep.Sites)
	}
	if found.Conditional || found.Assumption != "" {
		t.Errorf("declined site must not read as conditional: %+v", found)
	}

	rep = analyseJSON(t, dir, nil, "-trust-io-contract", ".")
	found = nil
	for i := range rep.Sites {
		if rep.Sites[i].Function == "emit" {
			found = &rep.Sites[i]
		}
	}
	if found == nil || !found.Proposed || !found.Conditional || found.Assumption == "" {
		t.Fatalf("with -trust-io-contract the concrete-writer site must be proposed and conditional with a named assumption: %+v", rep.Sites)
	}
	if rep.Summary.Conditional != 1 {
		t.Errorf("summary conditional=%d, want 1", rep.Summary.Conditional)
	}
}

// Unit tests for argument validation and fingerprint comparison.
func TestParseGoArgsValidation(t *testing.T) {
	for _, tc := range []struct {
		name string
		cmd  string
		args []string
		opt  bool
		want string // substring of error; empty means ok
	}{
		{"ok build", "build", []string{"-o", "x", "./..."}, true, ""},
		{"overlay eq", "build", []string{"-overlay=x.json", "."}, true, "conflicting overlay"},
		{"overlay value", "test", []string{"-overlay", "x.json", "."}, false, "conflicting overlay"},
		{"modfile", "build", []string{"-modfile=x.mod", "."}, true, "unsupported"},
		{"buildmode unsupported", "build", []string{"-buildmode=c-shared", "."}, true, "unsupported go build flag"},
		{"race optimised", "build", []string{"-race", "."}, true, "unsupported with -optimise"},
		{"race stock", "build", []string{"-race", "."}, false, ""},
		{"ldflags optimised", "test", []string{"-ldflags=-s", "."}, true, "unsupported with -optimise"},
		{"test -args terminal", "test", []string{"-run", "T", ".", "-args", "-overlay"}, true, ""},
		{"missing value", "build", []string{"-o"}, true, "requires a value"},
		{"unknown flag", "build", []string{"-frobnicate", "."}, true, "unsupported go build flag"},
	} {
		p, err := parseGoArgs(tc.cmd, tc.args, tc.opt)
		if tc.want == "" {
			if err != nil {
				t.Errorf("%s: unexpected error %v", tc.name, err)
			}
			_ = p
			continue
		}
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err=%v want containing %q", tc.name, err, tc.want)
		}
	}
	// -args really is terminal and its payload is never parsed as flags.
	p, err := parseGoArgs("test", []string{"-run", "T", ".", "-args", "-overlay=evil"}, true)
	if err != nil || len(p.Terminal) != 1 || p.Terminal[0] != "-overlay=evil" {
		t.Errorf("terminal -args handling: %v %+v", err, p)
	}
}

func TestFingerprintUnits(t *testing.T) {
	if got := normalizeTags("b,a, a  c"); fmt.Sprint(got) != "[a b c]" {
		t.Errorf("normalizeTags=%v", got)
	}
	if normalizeTags("") != nil {
		t.Error("empty tags must normalize to nil")
	}
	a := buildContext{GoVersion: "go1.27.5", GOOS: "linux", GOARCH: "amd64", Tags: []string{"x"}, Patterns: []string{"."}, Modules: []string{"m@v1"}}
	if mm := a.mismatches(a); len(mm) != 0 {
		t.Errorf("identical contexts must match: %v", mm)
	}
	b := a
	b.GoVersion = "go9.9.9"
	b.Tags = []string{"y"}
	b.Modules = []string{"m@v2"}
	mm := a.mismatches(b)
	if len(mm) != 3 {
		t.Errorf("expected 3 mismatches (toolchain, tags, modules), got %v", mm)
	}
	if v, err := parseGoVersion("go version go1.27.5 linux/amd64\n"); err != nil || v != "go1.27.5" {
		t.Errorf("parseGoVersion=%q err=%v", v, err)
	}
	if _, err := parseGoVersion("nonsense"); err == nil {
		t.Error("parseGoVersion must reject garbage")
	}
	f := &optFlags{Tags: "x"}
	p := &parsedGoArgs{}
	if got := goArgsWithTags([]string{"."}, p, f); len(got) == 0 || got[0] != "-tags=x" {
		t.Errorf("tags must be injected for the go tool: %v", got)
	}
}

func TestUnifiedDiffShape(t *testing.T) {
	d := unifiedDiff("main.go", []byte("a\nb\nc\nd\ne\nf\ng\n"), []byte("a\nb\nC\nd\ne\nf\ng\n"))
	for _, want := range []string{"--- a/main.go", "+++ b/main.go", "@@ -1,6 +1,6 @@", "-c", "+C"} {
		if !strings.Contains(d, want) {
			t.Errorf("diff missing %q:\n%s", want, d)
		}
	}
	a := unifiedDiff("abs.go", []byte("x\n"), []byte("y\n"))
	if !strings.HasPrefix(a, "--- a/abs.go\n") {
		t.Errorf("relative header form wrong:\n%s", a)
	}
}
