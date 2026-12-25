package tests

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const traced = `package main

import "fmt"

type User struct {
	name string
	tags []string
}

func pick(xs []int, i int) int {
	return xs[i]
}

func (u User) probe(xs []int) int {
	return pick(xs, len(u.name) + 2)
}

func main() {
	u := User{name: "ann" + "a", tags: []string{"x", "y"}}
	xs := []int{1, 2, 3}
	fmt.Println(u.name, u.probe(xs))
}
`

// A panic prints the Alloy functions it happened in, with their lines, at every
// optimisation level; and a debugger sees lines and values.
func TestTraceAndDebugger(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("stack traces are there on Linux only")
	}
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang is not installed")
	}
	dir := t.TempDir()
	alloyc := filepath.Join(dir, "alloyc")
	build := exec.Command("go", "build", "-o", alloyc, "github.com/anicoll/alloy/lang/cmd/alloyc")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building alloyc: %v\n%s", err, out)
	}
	if err := os.WriteFile(filepath.Join(dir, "p.alloy"), []byte(traced), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, flags := range [][]string{{"-O0"}, {"-O3"}, {"-O3", "-g"}} {
		args := append(append([]string{"build", "-o", "p"}, flags...), "p.alloy")
		if out, errOut, code := command(dir, "", time.Minute, alloyc, args...); code != 0 {
			t.Fatalf("%v: %s%s", flags, out, errOut)
		}
		_, got, code := command(dir, "", time.Minute, filepath.Join(dir, "p"))
		want := "stack trace:\n  main.pick\n      p.alloy:11\n  main.User.probe\n      p.alloy:15\n  main.main\n      p.alloy:21\n"
		if code != 2 || !strings.Contains(got, want) {
			t.Errorf("%v: status %d, stderr:\n%s", flags, code, got)
		}
		cmd := exec.Command(filepath.Join(dir, "p"))
		cmd.Env = append(os.Environ(), "ALLOY_BACKTRACE=0")
		out, _ := cmd.CombinedOutput()
		if strings.Contains(string(out), "stack trace") || !strings.Contains(string(out), "index out of range") {
			t.Errorf("%v with ALLOY_BACKTRACE=0:\n%s", flags, out)
		}
	}
	gdb, err := exec.LookPath("gdb")
	if err != nil {
		t.Log("gdb is not installed")
		return
	}
	if out, errOut, code := command(dir, "", time.Minute, alloyc, "build", "-o", "p", "-O0", "-g", "p.alloy"); code != 0 {
		t.Fatalf("%s%s", out, errOut)
	}
	printers, err := filepath.Abs("../editors/gdb/alloy.py")
	if err != nil {
		t.Fatal(err)
	}
	out, errOut, _ := command(dir, "", time.Minute, gdb, "-nx", "-batch", "-x", printers,
		"-ex", "break p.alloy:11", "-ex", "run", "-ex", "bt", "-ex", "p i", "-ex", "p xs", "-ex", "up", "-ex", "p u", filepath.Join(dir, "p"))
	if strings.Contains(out+errOut, "ptrace") {
		t.Skip("gdb may not trace processes here")
	}
	for _, want := range []string{"at p.alloy:11", "at p.alloy:15", "$1 = 6", "{1, 2, 3}", `name = "anna"`, `{"x", "y"}`} {
		if !strings.Contains(out, want) {
			t.Errorf("gdb output lacks %q:\n%s%s", want, out, errOut)
		}
	}
}
