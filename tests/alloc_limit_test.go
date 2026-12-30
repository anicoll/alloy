package tests

import (
	"os"
	"os/exec"
	"path/filepath"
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
