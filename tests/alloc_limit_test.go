package tests

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Allocation limits and benchmark counts (testing.MaxAllocs, allocs/op).
func TestAllocLimit(t *testing.T) {
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang is not installed")
	}
	tmp := t.TempDir()
	alloyc := filepath.Join(tmp, "alloyc")
	build := exec.Command("go", "build", "-o", alloyc, "github.com/anicoll/alloy/cmd/alloyc")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building alloyc: %v\n%s", err, out)
	}
	src := `package main

import (
	"strings"
	"testing"
)

func main() {}

func TestGetNoAlloc(t mut testing.T) {
	m := map[string]int{"a": 1, "b": 2}
	t.MaxAllocs(0, func() {
		testing.Keep(m.get_or("a", 0))
	})
}

func TestIndexNoAlloc(t mut testing.T) {
	s := "hello world hello"
	t.MaxAllocs(0, func() {
		testing.Keep(strings.Index(s, "world"))
	})
}

func BenchAppend(b mut testing.B) {
	for i := 0; i < b.N; i++ {
		xs := []int{}
		for j := 0; j < 10; j++ {
			xs.append(j)
		}
		testing.Keep(xs[9])
	}
}
`
	dir := filepath.Join(tmp, "p")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(s string) {
		if err := os.WriteFile(filepath.Join(dir, "a_test.alloy"), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(src)
	out, errOut, code := command(dir, "", time.Minute, alloyc, "test", "-v", ".")
	out += errOut
	if code != 0 {
		t.Fatalf("exit status %d:\n%s", code, out)
	}
	for _, want := range []string{"PASS: TestGetNoAlloc", "PASS: TestIndexNoAlloc"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}

	// Over the limit: the test fails and names the allocating line (make is
	// on line 37 of the extended source).
	fail := src + `
func TestTooManyAllocs(t mut testing.T) {
	t.MaxAllocs(0, func() {
		n := testing.Opaque(4)
		xs := make([]int, n)
		xs[0] = 7
		testing.Keep(xs)
	})
}
`
	write(fail)
	out, errOut, code = command(dir, "", time.Minute, alloyc, "test", "-v", "-run", "TestTooManyAllocs", ".")
	out += errOut
	if code != 1 {
		t.Errorf("exit status %d, want 1:\n%s", code, out)
	}
	for _, want := range []string{"allocations are allowed", "a_test.alloy:37:9"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}

	write(src)
	out, errOut, code = command(dir, "", time.Minute, alloyc, "test", "-bench", ".", "-benchtime", "5ms", ".")
	if code != 0 || !strings.Contains(out, "BenchAppend") || !strings.Contains(out, "allocs/op") || !strings.Contains(out, "B/op") {
		t.Errorf("exit status %d:\n%s%s", code, out, errOut)
	}
	if strings.Contains(out, "0 allocs/op") {
		t.Errorf("append growth counted no allocations:\n%s", out)
	}

	// ResetTimer while the timer is stopped must not start counting: the
	// make between StopTimer and StartTimer stays out of allocs/op.
	resetStopped := src + `
func BenchResetStopped(b mut testing.B) {
	b.StopTimer()
	b.ResetTimer()
	for j := 0; j < 20; j++ {
		xs := make([]int, testing.Opaque(4))
		testing.Keep(xs)
	}
	b.StartTimer()
	for i := 0; i < b.N; i++ {
		testing.Keep(i + testing.Opaque(1))
	}
}
`
	write(resetStopped)
	out, errOut, code = command(dir, "", time.Minute, alloyc, "test", "-bench", "BenchResetStopped", "-benchtime", "5ms", ".")
	out += errOut
	if code != 0 {
		t.Fatalf("exit status %d:\n%s", code, out)
	}
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "BenchResetStopped") {
			if !strings.Contains(line, "0 allocs/op") || !strings.Contains(line, "0 B/op") {
				t.Errorf("stopped-phase allocations counted: %q", line)
			}
		}
	}
}

// Counting must cost a benchmark next to nothing, also when tasks allocate at
// the same time, and must still count all of them. A stopped timer counts
// nothing, so the same work timed with the clock is what it costs uncounted.
func TestAllocCountIsCheap(t *testing.T) {
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang is not installed")
	}
	dir := t.TempDir()
	src := `package main

import (
	"strconv"
	"testing"
	"time"
)

func makes(n int) {
	for i := 0; i < n; i++ {
		testing.Keep(make([]byte, testing.Opaque(16)))
	}
}

func inTasks(n int) {
	a := go makes(n)
	b := go makes(n)
	c := go makes(n)
	d := go makes(n)
	a.wait()
	b.wait()
	c.wait()
	d.wait()
}

func BenchMake(b mut testing.B) {
	b.StopTimer()
	start := time.Now()
	inTasks(b.N)
	b.Log("uncounted " + strconv.Itoa(int(time.Since(start)) / b.N))
	b.StartTimer()
	inTasks(b.N)
}

func TestTasksCount(t mut testing.T) {
	inTasks(10)
	t.MaxAllocs(3999, func() { inTasks(1000) })
}
`
	if err := os.WriteFile(filepath.Join(dir, "a_test.alloy"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	alloyc := filepath.Join(dir, "alloyc")
	if out, err := exec.Command("go", "build", "-o", alloyc, "github.com/anicoll/alloy/cmd/alloyc").CombinedOutput(); err != nil {
		t.Fatalf("building alloyc: %v\n%s", err, out)
	}
	out, errOut, code := command(dir, "", time.Minute, alloyc, "test", "-run", "TestTasksCount", ".")
	if out += errOut; code != 1 || !strings.Contains(out, "64000 bytes in 4000 allocations") {
		t.Errorf("exit status %d, want 1 and 4000 allocations:\n%s", code, out)
	}
	out, errOut, code = command(dir, "", time.Minute, alloyc, "test", "-run", "none", "-bench", ".", "-benchtime", "100ms", ".")
	if out += errOut; code != 0 || !strings.Contains(out, "\t4 allocs/op\t64 B/op") {
		t.Fatalf("exit status %d, want 4 allocs/op:\n%s", code, out)
	}
	var uncounted, counted float64
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) == 2 && f[0] == "uncounted" {
			uncounted, _ = strconv.ParseFloat(f[1], 64) // the last round's
		}
		if len(f) > 2 && f[0] == "BenchMake" {
			counted, _ = strconv.ParseFloat(f[2], 64)
		}
	}
	// Counting on a shared total took over 10 times as long.
	if uncounted == 0 || counted > 5*uncounted {
		t.Errorf("%.0f ns/op counted, %.0f uncounted:\n%s", counted, uncounted, out)
	}
}

// Tests are built without optimisation, which keeps allocations that the
// program doesn't have, so a package with a limit is built with -O1. An
// allocation in std is named by the line that called into std.
func TestAllocLimitLevel(t *testing.T) {
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang is not installed")
	}
	dir := t.TempDir()
	alloyc := filepath.Join(dir, "alloyc")
	if out, err := exec.Command("go", "build", "-o", alloyc, "github.com/anicoll/alloy/cmd/alloyc").CombinedOutput(); err != nil {
		t.Fatalf("building alloyc: %v\n%s", err, out)
	}
	src := `package main

import (
	"strings"
	"testing"
)

func words(s string) int {
	n := 0
	for _, w := range strings.Split(s, " ") {
		n += len(w)
	}
	return n
}

func TestWords(t testing.T) {
	s := "a b c d e"
	atMost(t, 2, func() { testing.Keep(words(s)) })
}

func atMost(t testing.T, n int, f func()) {
	t.MaxAllocs(n, f)
}

func TestOver(t testing.T) {
	t.MaxAllocs(0, func() {
		testing.Keep(strings.Repeat("ab", testing.Opaque(40)))
	})
}

func TestProperty(t testing.T) {
	t.Check(func(g mut testing.Tape) {
		g.Fail("always")
	})
}
`
	if err := os.WriteFile(filepath.Join(dir, "a_test.alloy"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) string {
		out, errOut, code := command(dir, "", time.Minute, alloyc, append(append([]string{"test", "-v"}, args...), ".")...)
		if code != 1 {
			t.Errorf("exit status %d, want 1", code)
		}
		return out + errOut
	}
	out := run()
	for _, want := range []string{"PASS: TestWords", "FAIL: TestOver", "alloyc test -run TestProperty -replay"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
	// TestOver's call of Repeat is on line 27. Only Linux has the stack trace
	// that finds it.
	if runtime.GOOS == "linux" && (!strings.Contains(out, "a_test.alloy:27\n") || strings.Contains(out, "std/")) {
		t.Errorf("doesn't name line 27 of a_test.alloy:\n%s", out)
	}
	// A level that is given wins, also 0, and the command to see a failure
	// again keeps it.
	out = run("-O0")
	for _, want := range []string{"FAIL: TestWords", "alloyc test -O0 -run TestProperty -replay"} {
		if !strings.Contains(out, want) {
			t.Errorf("-O0: no %q in:\n%s", want, out)
		}
	}
}
