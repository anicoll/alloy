package driver

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/anicoll/alloy/lang/ast"
)

// TestOptions says which tests to run and how much to print.
type TestOptions struct {
	Run     string // only tests whose name contains this
	Verbose bool
	Timeout time.Duration // per test
}

// TestDirs finds the directories at or under root that hold _test.alloy files.
func TestDirs(root string) ([]string, error) {
	seen := map[string]bool{}
	var dirs []string
	err := filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.IsDir() && p != root && strings.HasPrefix(e.Name(), ".") {
			return filepath.SkipDir
		}
		if !e.IsDir() && testSource(e.Name()) {
			if d := filepath.Dir(p); !seen[d] {
				seen[d] = true
				dirs = append(dirs, d)
			}
		}
		return nil
	})
	sort.Strings(dirs)
	return dirs, err
}

// testMain gives the main package a main that runs the test named by its first
// argument. The program's own main is kept under another name, so that what
// only it uses stays used.
func (l *loader) testMain(input string) ([]string, error) {
	var names []string
	for _, f := range l.in.User[""] {
		if f == nil {
			continue
		}
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Recv != nil {
				continue
			}
			if fn.Name == "main" {
				fn.Name = "__program_main"
			}
			rest, ok := strings.CutPrefix(fn.Name, "Test")
			r, _ := utf8.DecodeRuneInString(rest)
			if ok && testSource(f.Path) && !unicode.IsLower(r) && len(fn.Params) == 1 && len(fn.TypeParams) == 0 {
				names = append(names, fn.Name)
			}
		}
	}
	sort.Strings(names)
	var b strings.Builder
	b.WriteString("package main\n\n")
	if len(names) == 0 {
		b.WriteString("func main() {}\n")
	} else {
		b.WriteString("import (\n\t\"os\"\n\t\"testing\"\n)\n\nfunc main() {\n\targs := os.Args()\n\tswitch args[1] {\n")
		for _, n := range names {
			fmt.Fprintf(&b, "\tcase %q:\n\t\tt := testing.T{}\n\t\t%s(t)\n\t\tif t.Failed() {\n\t\t\tos.Exit(1)\n\t\t}\n", n, n)
		}
		b.WriteString("\t}\n}\n")
	}
	l.in.User[""] = append(l.in.User[""], l.parse(filepath.Join(input, "alloyc_test_main.alloy"), []byte(b.String())))
	return names, nil
}

// Test builds the package in o.Input with its tests and runs each test in a
// process of its own. ok is false when one failed.
func Test(o Options, t TestOptions) (ok bool, err error) {
	start := time.Now()
	dir, err := os.MkdirTemp("", "alloyc-test-")
	if err != nil {
		return false, err
	}
	defer os.RemoveAll(dir)
	o.Out, o.Emit, o.tests = filepath.Join(dir, "tests"), "", true
	clock := &timer{on: o.Time, w: o.Stderr, last: time.Now()}
	p, err := frontend(&o, clock, stageAll)
	if err != nil || p == nil {
		return false, err
	}
	if err := backend(&o, clock, p); err != nil {
		return false, err
	}
	ok = true
	ran := 0
	for _, name := range o.testNames {
		if !strings.Contains(name, t.Run) {
			continue
		}
		ran++
		if t.Verbose {
			fmt.Fprintf(o.Stdout, "=== RUN   %s\n", name)
		}
		began := time.Now()
		ctx, cancel := context.WithTimeout(context.Background(), t.Timeout)
		cmd := exec.CommandContext(ctx, o.Out, name)
		cmd.Dir = o.Input // tests find their files beside them, as in Go
		var out bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &out
		cmd.WaitDelay = time.Second
		runErr := cmd.Run()
		timedOut := ctx.Err() != nil
		cancel()
		took := time.Since(began).Seconds()
		switch {
		case runErr != nil:
			ok = false
			fmt.Fprintf(o.Stdout, "--- FAIL: %s (%.2fs)\n%s", name, took, out.String())
			if timedOut {
				fmt.Fprintf(o.Stdout, "    stopped after %s\n", t.Timeout)
			}
		case t.Verbose:
			fmt.Fprintf(o.Stdout, "%s--- PASS: %s (%.2fs)\n", out.String(), name, took)
		}
	}
	word := "ok  "
	if !ok {
		word = "FAIL"
	}
	note := ""
	if ran == 0 {
		note = " [no tests to run]"
	}
	fmt.Fprintf(o.Stdout, "%s\t%s\t%.2fs%s\n", word, o.Input, time.Since(start).Seconds(), note)
	return ok, nil
}
