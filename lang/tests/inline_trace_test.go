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

const inlineTraced = `package main

import (
	"fmt"
	"os"
)

type Grid struct {
	w     int
	cells []int
}

func (g Grid) at(x int, y int) int {
	return g.cells[y*g.w+x]
}

func (g Grid) both(x int, y int) int {
	return g.at(x, y) +
		g.at(x+1, y)
}

func ratio(a int, b int) int {
	if b < 0 {
		panic("negative")
	}
	return a / b
}

func main() {
	g := Grid{w: 4, cells: make([]int, 12)}
	mode := os.Args[1]
	sum := 0
	for i := range 20 {
		if mode == "first" {
			sum += g.both(i, 0)
		} else if mode == "second" {
			sum += g.both(i-1, 0)
		} else if mode == "zero" {
			sum += ratio(i, 7-i)
		} else {
			sum += ratio(i,
				2 - i*3)
		}
	}
	fmt.Println(sum)
}
`

// A panic in a function that opt copied into its caller, and in a copy inside a
// copy, names the same functions and lines as without optimisation.
func TestTraceThroughCopies(t *testing.T) {
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang is not installed")
	}
	dir := t.TempDir()
	alloyc := filepath.Join(dir, "alloyc")
	build := exec.Command("go", "build", "-o", alloyc, "github.com/anicoll/alloy/lang/cmd/alloyc")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building alloyc: %v\n%s", err, out)
	}
	if err := os.WriteFile(filepath.Join(dir, "p.alloy"), []byte(inlineTraced), 0o644); err != nil {
		t.Fatal(err)
	}
	mir, _, _ := command(dir, "", time.Minute, alloyc, "build", "--emit=mir-opt", "p.alloy")
	for _, call := range []string{"= main.Grid.at(", "= main.Grid.both(", "= main.ratio("} {
		if strings.Contains(mir, call) {
			t.Errorf("%s was not copied: this test needs another example", call)
		}
	}
	frames := func(fs ...string) string {
		s := "stack trace:\n"
		for i := 0; i < len(fs); i += 2 {
			s += "  " + fs[i] + "\n      p.alloy:" + fs[i+1] + "\n"
		}
		return s
	}
	want := map[string]string{
		"first":    frames("main.Grid.at", "14", "main.Grid.both", "19", "main.main", "35"),
		"second":   frames("main.Grid.at", "14", "main.Grid.both", "18", "main.main", "37"),
		"zero":     frames("main.ratio", "26", "main.main", "39"),
		"negative": frames("main.ratio", "24", "main.main", "41"),
	}
	for _, flags := range [][]string{{"-O0"}, {"-O1"}, {"-O3"}, {"-O3", "-g"}} {
		args := append(append([]string{"build", "-o", "p"}, flags...), "p.alloy")
		if out, errOut, code := command(dir, "", time.Minute, alloyc, args...); code != 0 {
			t.Fatalf("%v: %s%s", flags, out, errOut)
		}
		for _, mode := range []string{"first", "second", "zero", "negative"} {
			_, got, code := command(dir, "", time.Minute, filepath.Join(dir, "p"), mode)
			if runtime.GOOS != "linux" { // only the message and its line
				_, line, _ := strings.Cut(want[mode], "p.alloy:")
				line, _, _ = strings.Cut(line, "\n")
				if code != 2 || !strings.HasSuffix(got, "\n    at p.alloy:"+line+"\n") {
					t.Errorf("%v %s: status %d, stderr:\n%s\nwant line %s", flags, mode, code, got, line)
				}
				continue
			}
			if code != 2 || !strings.HasSuffix(got, want[mode]) {
				t.Errorf("%v %s: status %d, stderr:\n%s\nwant\n%s", flags, mode, code, got, want[mode])
			}
		}
	}
}
