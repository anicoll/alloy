package driver

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestPGO(t *testing.T) {
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("no clang")
	}
	dir := t.TempDir()
	src, out := filepath.Join(dir, "p.alloy"), filepath.Join(dir, "p")
	build := func(text, pgo string) error {
		t.Helper()
		prog := "package main\n\nimport \"fmt\"\n\nfunc f(x int) int { if x % 3 == 0 { return x * 5 } ; return x + 1 }\n\nfunc main() {\n\ts := 0\n\tfor i := range 1000 { s += f(i) }\n\tfmt.Println(" + text + ", s)\n}\n"
		if err := os.WriteFile(src, []byte(prog), 0o644); err != nil {
			t.Fatal(err)
		}
		var msg bytes.Buffer
		return Build(Options{Input: src, Out: out, Opt: 3, PGO: pgo, Stderr: &msg, Stdout: &msg})
	}
	run := func(want string) {
		t.Helper()
		b, err := exec.Command(out).Output()
		if err != nil || string(b) != want {
			t.Fatalf("%q %v, want %q", b, err, want)
		}
	}
	for _, bad := range []string{filepath.Join(dir, "nowhere"), dir} {
		if err := build("1", bad); err == nil || !strings.Contains(err.Error(), "--pgo") {
			t.Errorf("--pgo=%s: %v", bad, err)
		}
	}
	tc, err := newToolchain(Options{Opt: 3})
	if err != nil {
		t.Fatal(err)
	}
	if err := build("1", "collect"); !tc.hasProfileRuntime() {
		if err == nil || !strings.Contains(err.Error(), "compiler-rt") {
			t.Errorf("without the profile runtime: %v", err)
		}
		t.Skip("clang has no profile runtime")
	} else if err != nil {
		t.Fatal(err)
	}
	run("1 1167498\n")
	if err := build("1", out+".profile"); err != nil {
		t.Fatal(err)
	}
	run("1 1167498\n")
	if err := build("2 + 1", out+".profile"); err != nil { // changed since
		t.Fatal(err)
	}
	run("3 1167498\n")
}
