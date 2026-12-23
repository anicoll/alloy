package main

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/slotgen"
)

// B10 (#121): a rewrite that does not compile must not end in exit status 0.
// The fixture's test file collides with a generated name, so the program
// builds and only its test build fails.
func TestReuseReportsBuildFailureB10(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the compiler")
	}
	bin := buildGolife(t)
	dir, _ := filepath.Abs(filepath.Join("..", "..", "testdata", "closeout", "b10_testpkg"))
	for name, out := range map[string][]string{"no_out": nil, "out": {"-out", t.TempDir()}} {
		t.Run(name, func(t *testing.T) {
			args := append([]string{"reuse", "-format=json", "-dir", dir}, out...)
			raw, err := exec.Command(bin, append(args, ".")...).Output()
			var ee *exec.ExitError
			if !errors.As(err, &ee) || ee.ExitCode() != 1 {
				t.Errorf("want exit status 1, got %v", err)
			}
			var rep struct {
				Transformed int
				Compiled    string
				Error       string `json:"compile_error"`
			}
			if err := json.Unmarshal(raw, &rep); err != nil {
				t.Fatalf("%v\n%s", err, raw)
			}
			if rep.Transformed != 1 || rep.Compiled != "failed" || !strings.Contains(rep.Error, "redeclared") {
				t.Errorf("rewritten and compiled must be reported separately: %+v", rep)
			}
		})
	}
	text, err := exec.Command(bin, "reuse", "-dir", dir, ".").Output()
	if err == nil || strings.Contains(string(text), "TRANSFORMED") || !strings.Contains(string(text), "compiled: FAILED") {
		t.Errorf("text report must not claim success (err %v):\n%s", err, text)
	}
}

// A variable named like something the element type or the length mentions
// must not change what the generated text means (#121).
func TestReuseShadowedNames(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	t.Setenv(slotgen.UnsafeEnv, "1") // slot reuse is switched off (docs/research/171)
	bin := buildGolife(t)
	dir, rep := reuseDir(t, bin, filepath.Join("..", "..", "testdata", "closeout", "shadow_elem"), "-typed", "-slots")
	by := map[string]string{}
	done := map[string]bool{}
	for _, s := range rep.Sites {
		if s.Kind == "slot" || strings.HasPrefix(s.Kind, "typed_") {
			by[s.Function], done[s.Function] = s.Reason, s.Transformed
		}
	}
	if done["shadowed"] || !strings.Contains(by["shadowed"], "shadowed_element_type") {
		t.Errorf("shadowed must be declined by name: %q", by["shadowed"])
	}
	if done["constLength"] || !strings.Contains(by["constLength"], "local_type_declared_in_loop") {
		t.Errorf("constLength must be declined: %q", by["constLength"])
	}
	if !done["plain"] || !done["put"] {
		t.Fatalf("plain and put must be transformed: %+v", rep.Sites)
	}
	if a, b := buildAndRun(t, dir, ""), buildAndRun(t, dir, rep.Overlay); a != b {
		t.Errorf("output changed: %q vs %q", a, b)
	}
}

// compileCheck runs golife reuse on dir and returns the exit status and the
// parsed report.
func compileCheck(t *testing.T, bin, dir string, args ...string) (int, struct {
	Transformed int
	Compiled    string
	Error       string `json:"compile_error"`
}) {
	t.Helper()
	var rep struct {
		Transformed int
		Compiled    string
		Error       string `json:"compile_error"`
	}
	raw, err := exec.Command(bin, append([]string{"reuse", "-format=json", "-dir", dir}, args...)...).Output()
	code := 0
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &rep); err != nil {
		t.Fatalf("exit %d: %v\n%s", code, err, raw)
	}
	return code, rep
}

func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	files["go.mod"] = "module treecase\n\ngo 1.23\n"
	for name, src := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// loopMain is a main package with one rewritable allocation.
const loopMain = `package main

var sink int

func serve(n int) {
	for i := 0; i < 3; i++ {
		buf := make([]byte, n)
		buf[0] = 1
		sink += int(buf[0])
	}
}

func main() { serve(1 << 16) }
`

// The overlay is keyed on resolved paths, and Go ignores it when built through
// a symlink: the check once reported ok for a rewrite that does not compile.
func TestReuseCompileCheckThroughSymlink(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the compiler")
	}
	bin := buildGolife(t)
	src, _ := filepath.Abs(filepath.Join("..", "..", "testdata", "closeout", "b10_testpkg"))
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(src, link); err != nil {
		t.Skip(err)
	}
	rel, err := filepath.Rel(mustGetwd(t), link)
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{link, rel} {
		if code, rep := compileCheck(t, bin, dir, "."); code != 1 || rep.Compiled != "failed" {
			t.Errorf("-dir %s: exit %d, %+v", dir, code, rep)
		}
	}
}

func mustGetwd(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return wd
}

// A test package that was broken before the rewrite is not blamed on it.
func TestReuseCompileCheckBrokenBeforeRewrite(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the compiler")
	}
	bin := buildGolife(t)
	for _, pkg := range []string{"main", "main_test"} {
		dir := writeTree(t, map[string]string{
			"main.go":   loopMain,
			"x_test.go": "package " + pkg + "\n\nimport \"testing\"\n\nfunc TestX(t *testing.T) { undefined() }\n",
		})
		if code, rep := compileCheck(t, bin, dir, "."); code != 1 || rep.Compiled != "incomplete" || !strings.Contains(rep.Error, "undefined") {
			t.Errorf("%s: exit %d, %+v", pkg, code, rep)
		}
	}
}

// Replacement files written inside the module must not become part of a
// package, on the check of the same run or the load of the next.
func TestReuseOutInsideModule(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the compiler")
	}
	bin := buildGolife(t)
	lib := "package a\n\nvar Sink int\n\nfunc F(n int) {\n\tfor i := 0; i < 3; i++ {\n\t\tbuf := make([]byte, n)\n\t\tSink += len(buf)\n\t}\n}\n"
	dir := writeTree(t, map[string]string{"a/a.go": lib, "b/b.go": strings.Replace(lib, "package a", "package b", 1)})
	for run := 1; run <= 2; run++ {
		if code, rep := compileCheck(t, bin, dir, "-out", filepath.Join(dir, "out"), "./..."); code != 0 || rep.Compiled != "ok" || rep.Transformed != 2 {
			t.Fatalf("run %d: exit %d, %+v", run, code, rep)
		}
	}
	// And the overlay still takes effect for those names: a broken
	// replacement breaks the build.
	if err := os.WriteFile(filepath.Join(dir, "out", "_0_a.go"), []byte("not go"), 0o644); err != nil {
		t.Fatal(err)
	}
	build := exec.Command("go", "build", "-overlay", filepath.Join(dir, "out", "overlay.json"), "./a")
	build.Dir = dir
	if out, err := build.CombinedOutput(); err == nil {
		t.Errorf("the overlay replacement was not compiled:\n%s", out)
	}
}

// go build refuses a package of test files only, which go test -c accepts.
func TestReuseCompileCheckTestOnlyPackage(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the compiler")
	}
	bin := buildGolife(t)
	dir := writeTree(t, map[string]string{
		"a/main.go":    loopMain,
		"it/x_test.go": "package it\n\nimport \"testing\"\n\nfunc TestX(t *testing.T) {}\n",
	})
	for _, patterns := range [][]string{{"./a", "./it"}, {"./..."}} {
		if code, rep := compileCheck(t, bin, dir, patterns...); code != 0 || rep.Compiled != "ok" {
			t.Errorf("%v: exit %d, %+v", patterns, code, rep)
		}
	}
}

// A slice of a named byte type is not []byte.
func TestReuseDeclinesNamedByte(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the compiler")
	}
	bin := buildGolife(t)
	dir := writeTree(t, map[string]string{"main.go": `package main

type B byte

var sink int

//go:noinline
func use(b []B) { sink += len(b) }

func made(n int) {
	for i := 0; i < 3; i++ {
		buf := make([]B, n)
		use(buf)
	}
}

func grown(n int) {
	for i := 0; i < 3; i++ {
		var buf []B
		for j := 0; j < n; j++ {
			buf = append(buf, 1)
		}
		use(buf)
	}
}

func main() {
	made(1 << 16)
	grown(1 << 16)
}
`})
	raw, err := exec.Command(bin, "reuse", "-growth", "-dir", dir, ".").CombinedOutput()
	if err != nil || strings.Count(string(raw), "named_byte_element") != 2 || !strings.Contains(string(raw), "0 transformed") {
		t.Errorf("both sites must be declined (%v):\n%s", err, raw)
	}
}

// The user builds the overlay from the directory they ran golife in. Through a
// symlink that spells every path differently, and Go ignores keys it does not
// see, building the original without a word.
func TestReuseOverlayAppliesThroughSymlink(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the compiler")
	}
	bin := buildGolife(t)
	lib := "package a\n\nvar Sink int\n\nfunc F(n int) {\n\tfor i := 0; i < 3; i++ {\n\t\tbuf := make([]byte, n)\n\t\tSink += len(buf)\n\t}\n}\n"
	real := writeTree(t, map[string]string{"main.go": loopMain, "a/a.go": lib})
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skip(err)
	}
	out := t.TempDir()
	reuse := exec.Command(bin, "reuse", "-out", out, "./...")
	reuse.Dir = link
	if b, err := reuse.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, b)
	}
	build := func(dir string) error {
		cmd := exec.Command("go", "build", "-overlay", filepath.Join(out, "overlay.json"), "-o", os.DevNull, "./...")
		cmd.Dir = dir
		b, err := cmd.CombinedOutput()
		if err != nil {
			t.Logf("%s: %s", dir, b)
		}
		return err
	}
	for _, dir := range []string{link, real} {
		if err := build(dir); err != nil {
			t.Fatalf("the rewrite must build from %s: %v", dir, err)
		}
	}
	// A broken replacement must break the build from both spellings.
	ents, err := filepath.Glob(filepath.Join(out, "_*.go"))
	if err != nil || len(ents) != 2 {
		t.Fatalf("want two replacement files: %v %v", ents, err)
	}
	for _, f := range ents {
		if err := os.WriteFile(f, []byte("not go"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range []string{link, real} {
		if build(dir) == nil {
			t.Errorf("the overlay was ignored when building from %s", dir)
		}
	}
}
