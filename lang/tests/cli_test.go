package tests

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestCLI goes through the life of a new program: new, run, test, fmt, build.
func TestCLI(t *testing.T) {
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang is not installed")
	}
	tmp := t.TempDir()
	alloyc := filepath.Join(tmp, "alloyc")
	build := exec.Command("go", "build", "-o", alloyc, "github.com/anicoll/alloy/lang/cmd/alloyc")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building alloyc: %v\n%s", err, out)
	}
	proj := filepath.Join(tmp, "hello")
	run := func(dir string, wantCode int, want string, args ...string) {
		t.Helper()
		out, errOut, code := command(dir, "", 2*time.Minute, alloyc, args...)
		if code != wantCode || !strings.Contains(out+errOut, want) {
			t.Errorf("alloyc %v: status %d, want %d with %q\n%s%s", args, code, wantCode, want, out, errOut)
		}
	}
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(proj, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run(tmp, 0, "created", "new", "hello")
	run(tmp, 1, "not empty", "new", "hello")
	run(proj, 0, "HELLO, Ann!", "run", ".", "--loud", "Ann")
	run(proj, 0, "--- PASS: TestGreeting", "test", "-v")
	run(proj, 0, "", "fmt", "-check")
	run(proj, 0, "", "build")
	run(tmp, 0, "alloyc version", "version")
	run(tmp, 2, "unknown command", "frobnicate")

	write("bad_test.alloy", "package main\n\nimport \"testing\"\n\nfunc TestError(t mut testing.T) {\nt.Errorf(\"got %d\", 1)\n}\n\n"+
		"func TestPanic(t mut testing.T) {\n\tx := []int{}\n\tt.Logf(\"%d\", x[3])\n}\n\nfunc TestFatal(t mut testing.T) {\n\tt.Fatal(\"stop\")\n\tt.Log(\"not reached\")\n}\n")
	run(proj, 1, "got 1", "test")
	run(proj, 1, "index out of range", "test", "-run", "Panic")
	run(proj, 1, "stop", "test", "-run", "Fatal")
	run(proj, 1, "bad_test.alloy", "fmt", "-check")
	run(proj, 0, "", "fmt", "-w")
	run(proj, 0, "", "fmt", "-check")

	write("bad_test.alloy", "package main\n\nimport \"testing\"\n\nfunc BenchCount(b mut testing.B) {\n\tb.SetBytes(8)\n\tfor i := 0; i < b.N; i++ {\n\t\ttesting.Keep(testing.Opaque(i) * 3)\n\t}\n}\n")
	run(proj, 0, "ns/op", "test", "-bench", ".", "-benchtime", "5ms")
	run(proj, 0, "--- PASS: TestGreeting", "test", "-v", "-parallel", "4")
	write("bad_test.alloy", "package main\n\nimport \"testing\"\n\nfunc BenchBad(b mut testing.B) {\n\tb.Fatalf(\"no %d\", 7)\n}\n")
	run(proj, 1, "no 7", "test", "-bench", "Bad")

	// The line in error is shown with a caret under it.
	write("e.alloy", "package main\n\nfunc f() {\n\t_ = 1 + \"a\"\n}\n")
	run(proj, 1, "\t_ = 1 + \"a\"\n    \t      ^\n", "check")
}
