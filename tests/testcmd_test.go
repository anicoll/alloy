package tests

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// testCommand builds alloyc and returns a function that writes the test files
// of a program and runs "alloyc test" on it.
func testCommand(t *testing.T) func(files map[string]string, args ...string) (out string, code int) {
	t.Helper()
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang is not installed")
	}
	alloyc := filepath.Join(t.TempDir(), "alloyc")
	if out, err := exec.Command("go", "build", "-o", alloyc, "github.com/anicoll/alloy/cmd/alloyc").CombinedOutput(); err != nil {
		t.Fatalf("building alloyc: %v\n%s", err, out)
	}
	return func(files map[string]string, args ...string) (string, int) {
		t.Helper()
		dir := t.TempDir()
		for name, text := range files {
			name = filepath.Join(dir, name)
			if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(name, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		out, errOut, code := command(dir, "", 2*time.Minute, alloyc, append([]string{"test"}, args...)...)
		return strings.ReplaceAll(out+errOut, dir, "DIR"), code
	}
}

// inOrder reports the first of the texts that doesn't come after those before it.
func inOrder(out string, texts ...string) (missing string, ok bool) {
	for _, s := range texts {
		_, after, found := strings.Cut(out, s)
		if !found {
			return s, false
		}
		out = after
	}
	return "", true
}

const meet = `package main

import (
	"os"
	"testing"
	"time"
)

func main() {}

// meet passes only if the other test runs at the same time.
func meet(t mut testing.T, mine string, other string) {
	dir := os.Getenv("MEET").unwrap()
	os.WriteTextFile(dir+"/"+mine, "").unwrap()
	for _ := range 1000 {
		if os.Exists(dir + "/" + other) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Error("alone")
}
`

func TestTestsRunInParallel(t *testing.T) {
	run := testCommand(t)
	one := func(name, mine, other string) string {
		return strings.Replace(meet, "// meet passes", "func "+name+"(t mut testing.T) {\n\tmeet(t, \""+mine+"\", \""+other+"\")\n}\n\n// meet passes", 1)
	}

	// Tests of one package, and of two.
	t.Setenv("MEET", t.TempDir())
	both := one("TestA", "a", "b") + "\nfunc TestB(t mut testing.T) {\n\tmeet(t, \"b\", \"a\")\n}\n"
	if out, code := run(map[string]string{"a_test.alloy": both}, "-parallel", "2"); code != 0 {
		t.Errorf("exit status %d\n%s", code, out)
	}
	t.Setenv("MEET", t.TempDir())
	out, code := run(map[string]string{"x/a_test.alloy": one("TestA", "a", "b"), "y/a_test.alloy": one("TestB", "b", "a")}, "-parallel", "2", "./...")
	if code != 0 {
		t.Errorf("exit status %d\n%s", code, out)
	}
	if s, ok := inOrder(out, "ok  \tDIR/x\t", "ok  \tDIR/y\t"); !ok {
		t.Errorf("no %q in its place in:\n%s", s, out)
	}

	// -parallel 1 runs them one after another, in order.
	t.Setenv("MEET", t.TempDir())
	log := `package main

import (
	"os"
	"testing"
)

func main() {}

func step(t mut testing.T, name string, before string) {
	log := os.Getenv("MEET").unwrap() + "/log"
	if got := os.ReadTextFile(log).or(""); got != before {
		t.Errorf("%s ran after %q", name, got)
	}
	os.WriteTextFile(log, before + name).unwrap()
}

func TestB(t mut testing.T) { step(t, "B", "A") }
func TestC(t mut testing.T) { step(t, "C", "AB") }
func TestA(t mut testing.T) { step(t, "A", "") }
`
	if out, code := run(map[string]string{"a_test.alloy": log}, "-parallel", "1"); code != 0 {
		t.Errorf("exit status %d\n%s", code, out)
	}
}

func TestTestReports(t *testing.T) {
	run := testCommand(t)
	src := `package main

import (
	"fmt"
	"os"
	"testing"
	"time"
)

func main() {}

func TestExit(t mut testing.T) {
	t.Error("wrong")
	os.Exit(0)
}

func TestFine(t mut testing.T) { fmt.Println("fine says so") }

func TestHang(t mut testing.T) {
	t.Log("before it hangs")
	time.Sleep(time.Hour)
}

func TestPanic(t mut testing.T) {
	xs := []int{}
	t.Logf("%d", xs[testing.Opaque(3)])
}

func TestSpin(t mut testing.T) {
	fmt.Println("before it spins")
	for testing.Opaque(1) == 1 {
	}
}

func TestZFatal(t mut testing.T) { t.Fatal("stop") }
`
	broken := "package main\n\nimport \"testing\"\n\nfunc main() {}\n\nfunc TestX(t mut testing.T) { nothing() }\n"
	good := "package main\n\nimport \"testing\"\n\nfunc main() {}\n\nfunc TestY(t mut testing.T) {}\n"
	out, code := run(map[string]string{"a/a_test.alloy": src, "b/a_test.alloy": broken, "c/a_test.alloy": good}, "-timeout", "2s", "./...")
	if code != 1 {
		t.Errorf("exit status %d", code)
	}
	want := []string{
		"--- FAIL: TestExit ", "    wrong\n", "    the test ended the program before it returned\n",
		"--- FAIL: TestHang ", "    before it hangs\n", "    stopped after 2s\n",
		"--- FAIL: TestPanic ", "index out of range [3]",
		"--- FAIL: TestSpin ", "before it spins\n", "    stopped after 2s\n",
		"--- FAIL: TestZFatal ", "    stop\nFAIL\tDIR/a\t",
		"FAIL\tDIR/b [build failed]\n",
		"ok  \tDIR/c\t",
	}
	if s, ok := inOrder(out, want...); !ok {
		t.Errorf("no %q in its place", s)
	}
	if strings.Contains(out, "TestFine") || strings.Contains(out, "fine says so") {
		t.Error("a test that passed is reported without -v")
	}
	if !strings.Contains(out, "undefined: nothing") {
		t.Error("the build error is missing")
	}
	if t.Failed() {
		t.Log(out)
	}
}

// A name that nothing has is a mistake, unless one of several packages has it.
func TestNoSuchTest(t *testing.T) {
	run := testCommand(t)
	src := "package main\n\nimport \"testing\"\n\nfunc main() {}\n\nfunc TestNAME(t mut testing.T) {}\n\nfunc BenchNAME(b mut testing.B) {}\n"
	files := map[string]string{"a/a_test.alloy": strings.ReplaceAll(src, "NAME", "One"), "b/a_test.alloy": strings.ReplaceAll(src, "NAME", "Two")}
	for _, c := range []struct {
		code int
		args []string
	}{
		{0, []string{"-run", "Two", "./..."}},
		{1, []string{"-run", "Three", "./..."}},
		{1, []string{"-run", "Two", "a"}},
		{0, []string{"-run", "none", "-bench", "Two", "-benchtime", "1ms", "./..."}},
		{1, []string{"-run", "none", "-bench", "Three", "-benchtime", "1ms", "./..."}},
		{0, []string{"./..."}},
	} {
		if out, code := run(files, c.args...); code != c.code {
			t.Errorf("%v: exit status %d, want %d\n%s", c.args, code, c.code, out)
		}
	}
}
