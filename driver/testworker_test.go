package driver

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"testing"
	"time"
)

// TestLoners checks which tests may not share a process with -group.
func TestLoners(t *testing.T) {
	src := `package lib

import (
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"testing"
)

extern func rand() int32

type Roller interface { Roll() int }

type Dice struct{ sides int }

func (d Dice) Roll() int { return int(rand()) % d.sides }

type Fixed struct{ n int }

func (f Fixed) Roll() int { return f.n }

func apply(f func() int) int { return f() }

func dice() int { return int(rand()) }

func TestCall(t mut testing.T) { _ = rand() }

func TestFuncValue(t mut testing.T) { _ = apply(dice) }

func TestClosure(t mut testing.T) { _ = apply(func() int { return dice() + 1 }) }

func TestTask(t mut testing.T) {
	x := go dice()
	_ = x.wait()
}

func TestChdir(t mut testing.T) { os.Chdir("/").unwrap() }

func TestExec(t mut testing.T) { _ = exec.Command("true").Run() }

func TestSignal(t mut testing.T) { signal.Ignore(os.Interrupt) }

func TestFiles(t mut testing.T) {
	os.WriteTextFile(os.TempDir()+"/a", fmt.Sprint(len(os.Args()))).unwrap()
}

func TestInterface(t mut testing.T) {
	rs := []Roller{Fixed{1}, Dice{6}}
	for _, r := range rs {
		_ = r.Roll()
	}
}

func TestPlain(t mut testing.T) {
	xs := parallel([]int{1, 2, 3}, func(x) { return x * 2 })
	xs.sort()
	t.Logf("%v", xs)
	if len(xs) != 3 {
		t.Fatal("wrong")
	}
}
`
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a_test.alloy"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, opt := range []int{0, 3} {
		o := Options{Input: dir, Opt: opt, Stdout: os.Stderr, Stderr: os.Stderr, tests: true}
		p, err := frontend(&o, &timer{}, stageAll)
		if err != nil {
			t.Fatal(err)
		}
		var alone []string
		for name, yes := range loners(p, o.testNames) {
			if yes {
				alone = append(alone, name)
			}
		}
		slices.Sort(alone)
		want := []string{"TestCall", "TestChdir", "TestClosure", "TestExec", "TestFuncValue", "TestInterface", "TestSignal", "TestTask"}
		if !slices.Equal(alone, want) {
			t.Errorf("-O%d: alone are %v, want %v", opt, alone, want)
		}
	}
}

// TestWaysApart runs the same tests in each of the ways, also the one that this
// system doesn't use.
func TestWaysApart(t *testing.T) {
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang is not installed")
	}
	src := `package lib

import (
	"ffi"
	"os"
	"os/exec"
	"testing"
	"time"
)

extern func close(fd int32) int32
extern func puts(s ffi.Ptr) int32
extern func write(fd int32, s ffi.Ptr, n int) int

func TestCPrints(t mut testing.T) {
	s := ffi.NewCString("said by C").unwrap()
	_ = puts(s.Ptr())
	t.Error("after C")
}

func TestDeadlock(t mut testing.T) { _ = <-make(chan int) }

func TestError(t mut testing.T) { t.Error("wrong") }

func TestExit(t mut testing.T) { os.Exit(0) }

func TestFatal(t mut testing.T) { t.Fatal("stop") }

func TestHang(t mut testing.T) {
	t.Log("before")
	time.Sleep(time.Hour)
}

func TestLeaves(t mut testing.T) { _ = exec.Command("sleep", "100").Start().unwrap() }

func TestNumbers(t mut testing.T) {
	s := ffi.NewCString("R 1 1\nE 1 0\nS 0 1\nW 1 -5\nx").unwrap()
	for fd := range 5 {
		_ = write(int32(fd), s.Ptr(), 27)
		_ = close(int32(fd))
	}
}

func TestPanic(t mut testing.T) { panic("here") }

func TestReadOnly(t mut testing.T) {
	d := os.MkdirTemp("", "").unwrap()
	os.WriteTextFile(d+"/x", "x").unwrap()
	os.Chmod(d, os.FileMode(0o500)).unwrap()
}

func TestReaped(t mut testing.T) {
	_ = exec.Command("true").Start().unwrap()
	time.Sleep(200 * time.Millisecond)
}

func TestPass(t mut testing.T) { t.Log("fine") }

func TestTasks(t mut testing.T) {
	if xs := parallel([]int{1, 2, 3}, func(x) { return x * 2 }); xs[2] != 6 {
		t.Error("wrong")
	}
}

func TestZPass(t mut testing.T) { t.Log("fine") }
`
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a_test.alloy"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	usual := ownProcess
	defer func() { ownProcess = usual }()
	var first string
	for _, c := range []struct {
		own   apart
		group bool
	}{{inCopy, false}, {inProcess, false}, {usual(), true}} {
		ownProcess = func() apart { return c.own }
		var out bytes.Buffer
		if Test([]string{dir}, Options{CPU: "native", Stdout: &out, Stderr: &out}, TestOptions{Verbose: true, Group: c.group, Parallel: 4, Timeout: time.Second}) {
			t.Error("the tests passed")
		}
		got := regexp.MustCompile(`[0-9.]+s\b`).ReplaceAllString(out.String(), "TIME")
		if first == "" {
			first = got
			for _, want := range []string{"said by C\n    after C\n", "    wrong\n", "returned\n", "    stop\n", "    before\n", "left a program running", "panic: here\n", "deadlock", "PASS: TestNumbers ", "PASS: TestPass ", "PASS: TestReadOnly ", "PASS: TestReaped ", "PASS: TestTasks ", "PASS: TestZPass "} {
				if !bytes.Contains(out.Bytes(), []byte(want)) {
					t.Errorf("no %q in:\n%s", want, got)
				}
			}
		} else if got != first {
			t.Errorf("%+v gives\n%s\nand not\n%s", c, got, first)
		}
		if left, _ := os.ReadDir(tmp); len(left) > 0 {
			t.Errorf("%+v leaves %s", c, left[0].Name())
		}
	}
}
