package tests

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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
		dir, err := filepath.EvalSymlinks(t.TempDir()) // clashes show it like that
		if err != nil {
			t.Fatal(err)
		}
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
	"os/exec"
	"testing"
	"time"
)

func main() {}

// meet passes only if the other test runs at the same time. It uses files through
// other programs, as they would count as a clash.
func meet(t mut testing.T, mine string, other string) {
	dir := os.Getenv("MEET").unwrap()
	exec.Command("touch", dir+"/"+mine).Run().unwrap()
	for _ := range 1000 {
		if exec.Command("test", "-e", dir+"/"+other).Run().unwrap().Success() {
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
	for _, group := range []string{"-group=false", "-group"} {
		out, code := run(map[string]string{"a/a_test.alloy": src, "b/a_test.alloy": broken, "c/a_test.alloy": good}, group, "-timeout", "2s", "./...")
		if code != 1 {
			t.Errorf("%s: exit status %d", group, code)
		}
		checkReports(t, out)
	}
}

func checkReports(t *testing.T, out string) {
	t.Helper()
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

// What a test does to its process, its programs and its files ends with it.
func TestTestsKeptApart(t *testing.T) {
	run := testCommand(t)
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	src := `package main

import (
	"os"
	"os/exec"
	"os/signal"
	"testing"
	"time"
)

func main() {}

extern func srand(seed uint32)
extern func rand() int32

func TestAChdir(t mut testing.T) { os.Chdir("/").unwrap() }

func TestBDir(t mut testing.T) {
	if os.Getwd().unwrap() == "/" {
		t.Error("in the directory of another test")
	}
}

func TestCSeed(t mut testing.T) { srand(7) }

func TestDSeed(t mut testing.T) {
	a := rand()
	srand(1) // what C starts with
	if b := rand(); a != b {
		t.Errorf("rand gave %d, and %d at the start", a, b)
	}
}

func TestESignal(t mut testing.T) { signal.Ignore(os.Interrupt) }

func TestFTemp(t mut testing.T) {
	os.WriteTextFile(os.TempDir()+"/left", "").unwrap()
	_ = os.MkdirTemp("", "left-*").unwrap()
	t.Log("fatal with files left")
	t.Fatal("stop")
}

func TestGFree(t mut testing.T) {
	if n := len(os.ReadDir(os.TempDir()).unwrap()); n != 0 {
		t.Errorf("%d files of another test", n)
	}
}

func TestHLeaves(t mut testing.T) {
	_ = exec.Command("sleep", "4321").Start().unwrap()
}

func TestIWaits(t mut testing.T) {
	_ = exec.Command("sleep", "0").Run().unwrap()
}

func TestIZDaemon(t mut testing.T) {
	_ = exec.Command("setsid", "sleep", "4321").Start().unwrap()
	time.Sleep(100 * time.Millisecond)
}

func TestJLeavesAndHangs(t mut testing.T) {
	_ = exec.Command("sleep", "4321").Start().unwrap()
	time.Sleep(time.Hour)
}
`
	for _, group := range []string{"-group=false", "-group"} {
		// One place, so that the tests take turns on the same worker where they can.
		out, code := run(map[string]string{"a_test.alloy": src}, group, "-v", "-parallel", "1", "-timeout", "1s")
		if code != 1 {
			t.Errorf("%s: exit status %d", group, code)
		}
		if s, ok := inOrder(out, "--- PASS: TestAChdir", "--- PASS: TestBDir", "--- PASS: TestCSeed", "--- PASS: TestDSeed", "--- PASS: TestESignal",
			"--- FAIL: TestFTemp", "    stop\n", "--- PASS: TestGFree",
			"--- FAIL: TestHLeaves", "    the test left a program running, which was stopped\n",
			"--- PASS: TestIWaits", "--- FAIL: TestIZDaemon", "--- FAIL: TestJLeavesAndHangs", "    stopped after 1s\n"); !ok {
			t.Errorf("%s: no %q in its place in:\n%s", group, s, out)
		}
		if ps, _ := exec.Command("ps", "-Ao", "args").Output(); strings.Contains(string(ps), "sleep 4321") {
			t.Errorf("%s: a program that a test started still runs", group)
		}
		if left, _ := os.ReadDir(tmp); len(left) > 0 {
			t.Errorf("%s: %s is left in the temporary directory", group, left[0].Name())
		}
	}
}

// What a test can do with its t.
func TestTestMethods(t *testing.T) {
	run := testCommand(t)
	src := `package main

import (
	"os"
	"testing"
)

func main() {}

func check(t testing.T, n int) {
	if n > 2 {
		t.Errorf("%d is too much", n)
	}
}

func TestAShared(t testing.T) {
	scope {
		go check(t, 1)
		go check(t, 3)
	}
	if !t.Failed() { t.Log("not told") }
}

func TestBParts(t testing.T) {
	parallel([]int{1, 5}, func(n) {
		passed := t.Run(fmt.Sprintf("part %d", n), func(t) {
			t.Run("inner", func(t) { check(t, n) })
			if t.Failed() != (n == 5) { t.Error("wrong") }
		})
		if passed != (n == 1) { t.Error("wrong") }
	})
	t.Logf("failed: %v", t.Failed())
}

func TestCPartsPass(t testing.T) {
	if t.Run("fine", func(t) { t.Log("so far") }) { t.Log("passed") }
}

func TestDSkip(t testing.T) { t.Skipf("no %s here", "net") }

func TestESkipFailed(t testing.T) {
	t.Error("before")
	t.Skip("why")
}

func TestESkipPartFailed(t testing.T) {
	t.Error("before")
	t.Run("part", func(t) { t.Skip("why") })
}

func TestFSkipPart(t testing.T) {
	t.Run("part", func(t) { t.Skip("none") })
	t.Error("went on")
}

func TestGFatalInTask(t testing.T) {
	c := make(chan int)
	scope {
		for _ := range 8 {
			go t.Run("task", func(t) { t.Fatalf("stop") })
		}
		_ = <-c
	}
}

func old(t mut testing.T) { t.Fail() }

func TestHOld(t mut testing.T) { old(t) }

func TestITempDir(t testing.T) {
	a, b := t.TempDir(), t.TempDir()
	if a == b || !os.Exists(a) || !os.Exists(b) { t.Error("no two directories") }
	os.WriteTextFile(a+"/x", "x").unwrap()
}

func TestJTwoLocks(t testing.T) {
	t.Lock("a")
	t.Lock("b")
}
`
	src = strings.Replace(src, "import (", "import (\n\t\"fmt\"", 1)
	for _, group := range []string{"-group=false", "-group"} {
		out, code := run(map[string]string{"a_test.alloy": src}, group, "-v", "-timeout", "20s")
		if code != 1 {
			t.Errorf("%s: exit status %d", group, code)
		}
		if s, ok := inOrder(out, "--- FAIL: TestAShared", "\n    3 is too much\n===",
			"--- FAIL: TestBParts", "\n    part 5: inner: 5 is too much\n    failed: true\n===",
			"\n    fine: so far\n    passed\n--- PASS: TestCPartsPass",
			"\n    no net here\n--- SKIP: TestDSkip",
			"--- FAIL: TestESkipFailed", "\n    before\n    why\n===",
			"--- FAIL: TestESkipPartFailed", "\n    before\n    part: why\n===",
			"\n    part: none\n--- SKIP: TestFSkipPart",
			"--- FAIL: TestGFatalInTask", "    task: stop\n",
			"--- FAIL: TestHOld", "--- PASS: TestITempDir",
			"--- FAIL: TestJTwoLocks", "give all names to one t.Lock",
			"FAIL\t", " [2 skipped]\n"); !ok {
			t.Errorf("%s: no %q in its place in:\n%s", group, s, out)
		}
	}
}

// Tests that ask for the same name, or to be alone, are kept apart, in all
// packages, and those that don't are not.
func TestTestLocks(t *testing.T) {
	run := testCommand(t)
	src := `package main

import (
	"os"
	"testing"
	"time"
)

func main() {}

func use(t testing.T, name string) {
	path := os.Getenv("MEET").unwrap() + "/" + name
	if os.Exists(path) { t.Error("in use") }
	os.WriteTextFile(path, "").unwrap()
	time.Sleep(300 * time.Millisecond)
	os.Remove(path).unwrap()
}

func TestUseA(t testing.T) {
	t.Lock("a", "b")
	use(t, "a")
	use(t, "b")
}

func TestUseB(t testing.T) {
	t.Lock("b")
	use(t, "b")
}

func TestUseC(t testing.T) {
	t.Lock("a")
	use(t, "a")
}

func TestUseLeaves(t testing.T) {
	t.Lock("a")
	t.Fatal("stop")
}

func TestMeetA(t testing.T) { meet(t, "PKGa", "PKGb") }

func TestMeetB(t testing.T) { meet(t, "PKGb", "PKGa") }

func meet(t testing.T, mine string, other string) {
	t.Lock(mine.clone())
	dir := os.Getenv("MEET").unwrap()
	os.WriteTextFile(dir+"/"+mine, "").unwrap()
	for !os.Exists(dir + "/" + other) { time.Sleep(10 * time.Millisecond) }
}

func TestUseZAlone(t testing.T) {
	t.Alone()
	use(t, "a")
	use(t, "b")
}
`
	files := map[string]string{}
	for _, p := range []string{"x", "y"} {
		files[p+"/a_test.alloy"] = strings.ReplaceAll(src, "PKG", p)
	}
	for _, args := range [][]string{{"-group=false"}, {"-group"}, {"-run", "Use", "-parallel", "1"}} {
		t.Setenv("MEET", t.TempDir())
		// The six that use a or b need more than 3 s in all, so waiting can't count.
		out, code := run(files, append([]string{"-parallel", "8", "-timeout", "2500ms", "./..."}, args...)...)
		if code != 1 || strings.Count(out, "--- FAIL: ") != 2 || strings.Count(out, "--- FAIL: TestUseLeaves") != 2 {
			t.Errorf("%v: exit status %d:\n%s", args, code, out)
		}
	}
}

// Tests that use the same file or port are named, whether or not it went wrong.
func TestTestClashes(t *testing.T) {
	run := testCommand(t)
	src := `package main

import (
	"net"
	"os"
	"testing"
)

func main() {}

func write(name string) { os.WriteTextFile(name, "x").unwrap() }

func TestAWrites(t testing.T) { write("out.txt") }

func TestBReads(t testing.T) {
	_ = os.ReadTextFile("../x/./out.txt")
	panic("the notes are not lost")
}

func TestCPort(t testing.T) {
	for _ := range 2 {
		_ = net.Listen("tcp", ":0")
	}
	_ = net.Listen("tcp", "127.0.0.1:PORT")
}

func TestDLocked(t testing.T) {
	t.Lock("a", "locked")
	write("locked.txt")
}

func TestELocked(t testing.T) {
	t.Lock("locked", "b")
	write("locked.txt")
}

func TestFAlone(t testing.T) {
	t.Alone()
	write("locked.txt")
}

func TestGOwn(t testing.T) {
	os.MkdirAll("made").unwrap()
	write("made/g")
	write(t.TempDir() + "/x")
	write(os.TempDir() + "/x")
}

func TestHOwn(t testing.T) {
	os.MkdirAll("made").unwrap()
	write("made/h")
	write(os.TempDir() + "/x")
}

func TestIOnlyRead(t testing.T) { _ = os.ReadTextFile("a_test.alloy") }

func TestJOnlyRead(t testing.T) { _ = os.ReadTextFile("a_test.alloy") }

func TestKTooLate(t testing.T) {
	_ = os.Exists("late.txt")
	t.Lock("locked")
}

func TestLTooLate(t testing.T) {
	t.Lock("locked")
	write("late.txt")
}

func TestLinkA(t testing.T) {
	os.Symlink("linked", "link").unwrap()
	write("link")
}

func TestLinkB(t testing.T) { write("linked") }

func TestMFails(t testing.T) {
	_ = os.WriteTextFile("no/such/place", "x")
	_ = os.Remove("never/there")
	_ = net.Listen("tcp", "127.0.0.2:PORT")
}

func TestMFailsToo(t testing.T) {
	_ = os.WriteTextFile("no/such/place", "x")
	_ = os.Remove("never/there")
}

func TestMLists(t testing.T) { _ = os.ReadDir("listed") }

func TestNChanges(t testing.T) {
	os.MkdirAll("listed").unwrap()
	write("listed/n")
}

func TestORemoves(t testing.T) {
	os.MkdirAll("gone").unwrap()
	os.RemoveAll("gone").unwrap()
}

func TestPIsIn(t testing.T) { _ = os.Exists("gone/p") }
`
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(l.Addr().String())
	l.Close()
	src = strings.ReplaceAll(src, "PORT", port)
	some, _, _ := strings.Cut(src, "func TestDLocked")
	files := map[string]string{"x/a_test.alloy": src, "y/a_test.alloy": some}
	for _, group := range []string{"-group=false", "-group"} {
		out, code := run(files, group, "-parallel", "4", "./...")
		if code != 1 {
			t.Errorf("%s: exit status %d", group, code)
		}
		_, got, _ := strings.Cut(out, "FAIL\tDIR/y\t")
		_, got, _ = strings.Cut(got, "\n")
		want := `--- CLASH: DIR/x/gone/p
    TestORemoves in DIR/x makes, moves or removes it
    TestPIsIn in DIR/x reads it
--- CLASH: DIR/x/late.txt
    TestKTooLate in DIR/x reads it
    TestLTooLate in DIR/x writes it
--- CLASH: DIR/x/linked
    TestLinkA in DIR/x writes it
    TestLinkB in DIR/x writes it
--- CLASH: DIR/x/listed/n
    TestMLists in DIR/x lists its directory
    TestNChanges in DIR/x writes it
--- CLASH: DIR/x/out.txt
    TestAWrites in DIR/x writes it
    TestBReads in DIR/x reads it
    TestBReads in DIR/y reads it
--- CLASH: TCP port PORT
    TestCPort in DIR/x listens on it
    TestCPort in DIR/y listens on it
FAIL	tests that may run at the same time use the same file or port.
`
		want = strings.Replace(want, "PORT", port, 1)
		if !strings.HasPrefix(got, want) {
			t.Errorf("%s: want\n%s\nin its place in:\n%s", group, want, out)
		}
	}

	// One after another, nothing can clash.
	if out, _ := run(files, "-parallel", "1", "./..."); strings.Contains(out, "CLASH") {
		t.Errorf("-parallel 1: a clash in:\n%s", out)
	}
}

// alloyc can't see all that tests share, so it tries again those that failed.
func TestTestsThatPassAlone(t *testing.T) {
	run := testCommand(t)
	t.Setenv("MEET", t.TempDir())
	src := `package main

import (
	"os"
	"os/exec"
	"testing"
)

func main() {}

func TestAFirst(t testing.T) {
	path := os.Getenv("MEET").unwrap() + "/x"
	if !exec.Command("test", "-e", path.clone()).Run().unwrap().Success() {
		exec.Command("touch", path).Run().unwrap()
		t.Error("for the first time")
	}
}

func TestBAlways(t testing.T) { t.Error("always") }
`
	out, code := run(map[string]string{"a_test.alloy": src}, "-parallel", "2")
	if s, ok := inOrder(out, "--- FAIL: TestAFirst", "--- FAIL: TestBAlways", "FAIL\tDIR\t", "TestAFirst in DIR passes when it runs alone"); !ok || code != 1 || strings.Contains(out, "TestBAlways in DIR passes") {
		t.Errorf("exit status %d, no %q in its place in:\n%s", code, s, out)
	}
}

// -orders finds a test that depends on the order of its tasks, and says how to see
// it fail again.
func TestTestOrders(t *testing.T) {
	run := testCommand(t)
	src := `package main

import (
	"os"
	"testing"
	"time"
)

func main() {}

func add(n Mutex[int]) {
	v := 0
	n.with(func(x) { v = x })
	n.with(func(x) { x = v + 1 })
}

func TestLost(t testing.T) {
	os.WriteTextFile(t.TempDir()+"/x", "x").unwrap()
	n := mutex(0)
	scope {
		go add(n)
		go add(n)
	}
	n.with(func(x) {
		if x != 2 { t.Errorf("%d is not 2", x) }
	})
}

func TestLocked(t testing.T) {
	t.Lock("a")
	n := mutex(0)
	scope {
		for _ := range 2 {
			go n.with(func(x) { x++ })
		}
		go time.Sleep(time.Hour)
	}
	n.with(func(x) {
		if x != 2 { t.Errorf("%d is not 2", x) }
	})
}

func TestNoTasks(t testing.T) { t.Lock("a") }
`
	files := map[string]string{"a_test.alloy": src}
	for _, group := range []string{"-group=false", "-group"} {
		out, code := run(files, group, "-v", "-orders", "200")
		if s, ok := inOrder(out, "--- PASS: TestLocked (", "s, 200 task orders)\n", "--- FAIL: TestLost", "\n    1 is not 2\n    in task order ",
			"; to see it again: ALLOY_SCHED_SEED=", " alloyc test -run TestLost DIR\n", "--- PASS: TestNoTasks (0.0", "s)\n"); !ok || code != 1 {
			t.Fatalf("%s: exit status %d, no %q in its place in:\n%s", group, code, s, out)
		}
		_, seed, _ := strings.Cut(out, "ALLOY_SCHED_SEED=")
		seed, _, _ = strings.Cut(seed, " ")
		t.Setenv("ALLOY_SCHED_SEED", seed)
		for range 3 {
			if out, code := run(files, "-run", "TestLost"); code != 1 || !strings.Contains(out, "\n    1 is not 2\n") {
				t.Errorf("%s: with seed %s, exit status %d:\n%s", group, seed, code, out)
			}
		}
		os.Unsetenv("ALLOY_SCHED_SEED")
	}
}

func TestTestSanitizers(t *testing.T) {
	run := testCommand(t)
	src := `package main

import "testing"

func main() {}

extern func malloc(n int) int
extern func memset(p int, c int, n int) int

func TestFine(t testing.T) {
	scope {
		go t.Log("one")
		go t.Log("two")
	}
}

func TestLeak(t testing.T) { _ = malloc(1000) }

func fill(p int, here Atomic) {
	here.add(1)
	for here.load() < 2 { // so that they run on two threads
	}
	for i := range 100000 {
		_ = memset(p, i, 1000)
	}
}

func TestRace(t testing.T) {
	p, here := malloc(1000), atomic(0)
	scope {
		go fill(p, here)
		go fill(p, here)
	}
}
`
	// On macOS the race of the two memsets isn't found, so the test also calls what
	// clang puts before each write in C.
	files := map[string]string{
		"a_test.alloy": strings.Replace(src, "_ = memset(p, i, 1000)", "_ = memset(p, i, 1000)\n\t\t__tsan_write8(p)", 1),
		"b_test.alloy": "package main\n\nextern func __tsan_write8(p int)\n",
	}
	out, code := run(files, "-sanitize=thread", "-v")
	if s, ok := inOrder(out, "--- PASS: TestFine", "--- PASS: TestLeak", "--- FAIL: TestRace", "data race"); !ok || code != 1 {
		t.Errorf("thread: exit status %d, no %q in its place in:\n%s", code, s, out)
	}
	if runtime.GOOS == "linux" && !strings.Contains(out, "a_test.alloy:2") {
		t.Errorf("thread: the race has no line in:\n%s", out)
	}
	if out, code := run(files, "-sanitize=thread", "-orders", "3"); code != 2 {
		t.Errorf("thread and orders: exit status %d:\n%s", code, out)
	}
	if runtime.GOOS != "linux" {
		return // leaks aren't looked for elsewhere
	}
	out, code = run(map[string]string{"a_test.alloy": src}, "-sanitize", "-v", "-run", "e")
	if s, ok := inOrder(out, "--- PASS: TestFine", "--- FAIL: TestLeak", "1000 byte(s)", "a_test.alloy:17"); !ok || code != 1 {
		t.Errorf("address: exit status %d, no %q in its place in:\n%s", code, s, out)
	}
}

// A test that is stopped shows where its tasks wait.
func TestTestWaits(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("there are no stack traces")
	}
	run := testCommand(t)
	src := `package main

import (
	"testing"
	"time"
)

func main() {}

func receive(c chan int) { _ = <-c }

func outer(c chan int) {
	scope {
		go receive(c)
	}
}

func TestStuck(t mut testing.T) {
	c := make(chan int)
	scope {
		go outer(c)
		go time.Sleep(time.Hour)
	}
}
`
	for _, args := range [][]string{{"-O0"}, {"-O3"}, {"-group"}} {
		out, code := run(map[string]string{"a_test.alloy": src}, append(args, "-timeout", "500ms")...)
		if code != 1 {
			t.Errorf("%v: exit status %d", args, code)
		}
		for _, want := range []string{"main.TestStuck\n", "a_test.alloy:22", "main.receive\n", "a_test.alloy:10", "main.outer", "    stopped after 500ms\n"} {
			if !strings.Contains(out, want) {
				t.Errorf("%v: no %q in:\n%s", args, want, out)
			}
		}
	}
}

// An interrupt ends the tests, which aren't in the terminal's process group.
// An interrupt ends all tests, also those that wait for a place, and leaves nothing.
func TestInterruptTests(t *testing.T) {
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang is not installed")
	}
	tmp := t.TempDir()
	alloyc := filepath.Join(tmp, "alloyc")
	if out, err := exec.Command("go", "build", "-o", alloyc, "github.com/anicoll/alloy/cmd/alloyc").CombinedOutput(); err != nil {
		t.Fatalf("building alloyc: %v\n%s", err, out)
	}
	src := "package main\n\nimport (\n\t\"os\"\n\t\"testing\"\n\t\"time\"\n)\n\nfunc main() {}\n\n" +
		"func run() {\n\tos.WriteTextFile(\"started\", os.TempDir()).unwrap()\n\ttime.Sleep(time.Hour)\n}\n"
	for i := range 100 {
		src += fmt.Sprintf("\nfunc TestX%d(t mut testing.T) { run() }\n", i)
	}
	dir := filepath.Join(tmp, "p")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a_test.alloy"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(alloyc, "test", "-parallel", "8")
	cmd.Dir = dir
	all := t.TempDir()
	cmd.Env = append(os.Environ(), "TMPDIR="+all)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var files []byte
	for range 600 {
		if files, _ = os.ReadFile(filepath.Join(dir, "started")); len(files) > 0 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if len(files) == 0 {
		t.Error("the test didn't start")
	}
	_ = cmd.Process.Signal(os.Interrupt)
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err == nil {
			t.Error("alloyc ended well")
		}
	case <-time.After(20 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatal("alloyc goes on after an interrupt")
	}
	if ps, _ := exec.Command("ps", "-Ao", "args").Output(); strings.Contains(string(ps), all) {
		t.Error("the test still runs")
	}
	if left, _ := os.ReadDir(all); len(left) > 0 {
		t.Errorf("%s is left", left[0].Name())
	}
}

// The tests of all examples pass at the same time, again and again.
func TestExamplesTogether(t *testing.T) {
	testCommand(t) // is there clang?
	alloyc := filepath.Join(t.TempDir(), "alloyc")
	if out, err := exec.Command("go", "build", "-o", alloyc, "github.com/anicoll/alloy/cmd/alloyc").CombinedOutput(); err != nil {
		t.Fatalf("building alloyc: %v\n%s", err, out)
	}
	for i := range 25 {
		began := time.Now()
		if out, errOut, code := command("../examples", "", 5*time.Minute, alloyc, "test", "-parallel", "16", "./..."); code != 0 {
			t.Fatalf("run %d: exit status %d\n%s%s", i, code, out, errOut)
		}
		if i < 2 {
			t.Logf("run %d took %.1f s", i, time.Since(began).Seconds())
		}
	}
}
