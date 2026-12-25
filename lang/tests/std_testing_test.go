package tests

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The parts of std/testing that only a test or benchmark can call.
func TestStdTesting(t *testing.T) {
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang is not installed")
	}
	tmp := t.TempDir()
	alloyc := filepath.Join(tmp, "alloyc")
	build := exec.Command("go", "build", "-o", alloyc, "github.com/anicoll/alloy/lang/cmd/alloyc")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building alloyc: %v\n%s", err, out)
	}
	src := `package main

import "testing"

func main() {}

func TestFail(t mut testing.T) {
	if t.Failed() {
		t.Fatal("failed before anything did")
	}
	t.Fail()
	if t.Failed() {
		t.Log("went on after Fail")
	}
}

func TestFailNow(t mut testing.T) {
	t.Logf("before %d", 1)
	t.FailNow()
	t.Log("not reached")
}

func BenchTimer(b mut testing.B) {
	b.StopTimer()
	b.StartTimer()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		testing.Keep(i + testing.Opaque(1))
	}
}
`
	dir := filepath.Join(tmp, "p")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a_test.alloy"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	out, errOut, code := command(dir, "", time.Minute, alloyc, "test", "-v", ".")
	out += errOut
	if code != 1 {
		t.Errorf("exit status %d, want 1", code)
	}
	for _, want := range []string{"went on after Fail", "before 1", "FAIL: TestFail ", "FAIL: TestFailNow"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "not reached") {
		t.Errorf("FailNow went on:\n%s", out)
	}

	// Benchmarks run only when the tests pass.
	ok := strings.ReplaceAll(strings.ReplaceAll(src, "\tt.Fail()\n", ""), "\tt.FailNow()\n", "")
	if err := os.WriteFile(filepath.Join(dir, "a_test.alloy"), []byte(ok), 0o644); err != nil {
		t.Fatal(err)
	}
	out, errOut, code = command(dir, "", time.Minute, alloyc, "test", "-bench", ".", "-benchtime", "5ms", ".")
	if code != 0 || !strings.Contains(out, "BenchTimer") {
		t.Errorf("exit status %d:\n%s%s", code, out, errOut)
	}
}
