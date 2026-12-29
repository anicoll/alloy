package driver

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/target"
)

// TestOptions says which tests to run and how much to print.
type TestOptions struct {
	Run     string // only tests whose name contains this
	Verbose bool
	Timeout time.Duration // per test

	Parallel  int           // how many tests may run at once
	Bench     string        // run the benchmarks whose name contains this; "." is all, "" none
	BenchTime time.Duration // how long to time each benchmark

	Inputs int    // tapes to try for each property check; below 1 means 100
	Replay string // token from a failing check; replay it instead of searching
	Seed   uint64 // scheduler seed recorded in tokens, unless ALLOY_SCHED_SEED is set
}

// TestDirs finds the directories at or under root that hold _test.alloy
// files for the host target.
func TestDirs(root string) ([]string, error) {
	host := target.Host()
	seen := map[string]bool{}
	var dirs []string
	err := filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.IsDir() && p != root && strings.HasPrefix(e.Name(), ".") {
			return filepath.SkipDir
		}
		if !e.IsDir() && target.Source(e.Name(), &host, true) && testSource(e.Name()) {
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

// testMain gives the main package a main that runs the test or benchmark named
// by its first argument. The program's own main is kept under another name, so
// that what only it uses stays used. Tests of a std package loaded from disk
// (a white-box _test.alloy beside its sources) run qualified, as P.TestX. A
// test name declared in both packages produces a duplicate switch case.
func (l *loader) testMain(input string) (names, benches []string, err error) {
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
			if !testSource(f.Path) || len(fn.Params) != 1 || len(fn.TypeParams) != 0 {
				continue
			}
			if isTestName(fn.Name, "Test") {
				names = append(names, fn.Name)
			} else if isTestName(fn.Name, "Bench") {
				benches = append(benches, fn.Name)
			}
		}
	}
	var wbNames, wbBenches []string
	if l.stdImp != "" {
		for _, f := range l.in.Std[l.stdImp] {
			if f == nil || !testSource(f.Path) {
				continue
			}
			for _, d := range f.Decls {
				fn, ok := d.(*ast.FuncDecl)
				if !ok || fn.Recv != nil || len(fn.Params) != 1 || len(fn.TypeParams) != 0 {
					continue
				}
				if isTestName(fn.Name, "Test") {
					wbNames = append(wbNames, fn.Name)
				} else if isTestName(fn.Name, "Bench") {
					wbBenches = append(wbBenches, fn.Name)
				}
			}
		}
	}
	sort.Strings(names)
	sort.Strings(benches)
	sort.Strings(wbNames)
	sort.Strings(wbBenches)
	allNames := append(append([]string{}, names...), wbNames...)
	sort.Strings(allNames)
	allBenches := append(append([]string{}, benches...), wbBenches...)
	sort.Strings(allBenches)
	var b strings.Builder
	b.WriteString("package main\n\n")
	if len(allNames)+len(allBenches) == 0 {
		b.WriteString("func main() {}\n")
	} else {
		b.WriteString("import (\n\t\"os\"\n\t\"testing\"\n")
		// The white-box package, when it has tests to call. "os" and
		// "testing" are already imported above under their own names.
		if len(wbNames)+len(wbBenches) > 0 && l.stdImp != "os" && l.stdImp != "testing" {
			if path.Base(l.stdImp) == l.stdPkg {
				fmt.Fprintf(&b, "\t%q\n", l.stdImp)
			} else {
				fmt.Fprintf(&b, "\t%s %q\n", l.stdPkg, l.stdImp)
			}
		}
		b.WriteString(")\n\nfunc main() {\n\targs := os.Args()\n\tswitch args[1] {\n")
		for _, n := range names {
			fmt.Fprintf(&b, "\tcase %q:\n\t\tt := testing.T{}\n\t\t%s(t)\n\t\tif t.Failed() {\n\t\t\tos.Exit(1)\n\t\t}\n", n, n)
		}
		for _, n := range wbNames {
			fmt.Fprintf(&b, "\tcase %q:\n\t\tt := testing.T{}\n\t\t%s.%s(t)\n\t\tif t.Failed() {\n\t\t\tos.Exit(1)\n\t\t}\n", n, l.stdPkg, n)
		}
		for _, n := range benches {
			fmt.Fprintf(&b, "\tcase %q:\n\t\ttesting.RunBenchmark(args[1], args[2], %s)\n", n, n)
		}
		for _, n := range wbBenches {
			fmt.Fprintf(&b, "\tcase %q:\n\t\ttesting.RunBenchmark(args[1], args[2], %s.%s)\n", n, l.stdPkg, n)
		}
		b.WriteString("\t}\n}\n")
	}
	l.in.User[""] = append(l.in.User[""], l.parse(filepath.Join(input, "alloyc_test_main.alloy"), []byte(b.String())))
	return allNames, allBenches, nil
}

// isTestName reports whether name is prefix followed by something that doesn't
// start in lower case, as in Go: TestX and Test_x, not Testimony.
func isTestName(name, prefix string) bool {
	rest, ok := strings.CutPrefix(name, prefix)
	r, _ := utf8.DecodeRuneInString(rest)
	return ok && !unicode.IsLower(r)
}

// Test builds the package in o.Input with its tests and runs each test in a
// process of its own. ok is false when one failed.
func Test(o Options, t TestOptions) (ok bool, err error) {
	if t.Replay != "" {
		if _, _, err := DecodeToken(t.Replay); err != nil {
			return false, err
		}
	}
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
	var selected []string
	for _, name := range o.testNames {
		if strings.Contains(name, t.Run) {
			selected = append(selected, name)
		}
	}
	ran := len(selected)
	ok = runTests(&o, t, selected)
	if t.Bench != "" && ok {
		for _, name := range o.benchNames {
			if t.Bench != "." && !strings.Contains(name, t.Bench) {
				continue
			}
			ran++
			cmd := exec.Command(o.Out, name, strconv.FormatInt(t.BenchTime.Nanoseconds(), 10))
			cmd.Dir = o.Input
			// A benchmark prints as it goes, and only one runs at a time.
			cmd.Stdout, cmd.Stderr = o.Stdout, o.Stdout
			if err := cmd.Run(); err != nil {
				ok = false
				fmt.Fprintf(o.Stdout, "--- FAIL: %s\n", name)
			}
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

// runTests runs each named test in a process of its own, up to t.Parallel at
// once, and reports them in the order given. A test that calls t.Check is
// probed once, then searched and shrunk with one forked attempt at a time;
// a replay token runs the one recorded attempt instead.
func runTests(o *Options, t TestOptions, names []string) bool {
	type checkFailure struct {
		inputs int
		shrunk int
		output string
		token  string
	}
	type result struct {
		out      string // the test's own output, protocol lines gone
		note     string
		failed   bool
		timedOut bool
		took     float64
		done     chan struct{}
		check    *checkFailure
	}
	inputs := t.Inputs
	if inputs < 1 {
		inputs = 100
	}
	results := make([]*result, len(names))
	slots := make(chan struct{}, max(t.Parallel, 1))
	for i := range results {
		results[i] = &result{done: make(chan struct{})}
	}
	go func() {
		for i, name := range names {
			slots <- struct{}{}
			go func(r *result, name string) {
				defer func() { <-slots; close(r.done) }()
				began := time.Now()
				defer func() { r.took = time.Since(began).Seconds() }()

				run := func(tape []uint64, seed uint64) attempt {
					return runAttempt(o, t, name, tape, seed)
				}
				// shrinkFrom shrinks a tape known to fail with sig
				// under seed and records the report for it.
				shrinkFrom := func(tape []uint64, sig string, seed uint64, n int) {
					tryRun := func(tp []uint64) (bool, string, string) {
						a := run(tp, seed)
						if a.timedOut {
							return false, "", a.output
						}
						return a.failed, a.signature, a.output
					}
					shrunk, count := shrinkTape(tryRun, cloneTape(tape), sig)
					final := run(shrunk, seed)
					r.check = &checkFailure{inputs: n, shrunk: count, output: stripProtocol(final.output), token: EncodeToken(seed, shrunk)}
					r.failed = true
				}

				if t.Replay != "" {
					seed, tape, err := DecodeToken(t.Replay)
					if err != nil {
						r.failed = true
						r.out = err.Error() + "\n"
						return
					}
					a := run(tape, seed)
					r.out = stripProtocol(a.output)
					r.timedOut = a.timedOut
					switch {
					case a.hasDone && a.failed:
						r.check = &checkFailure{inputs: 1, output: r.out, token: t.Replay}
						r.failed = true
					case a.hasDone:
						// The recorded tape passes now.
					case a.failed:
						r.check = &checkFailure{inputs: 1, output: r.out, token: t.Replay}
						r.failed = true
					}
					return
				}

				ctx, cancel := context.WithTimeout(context.Background(), t.Timeout)
				cmd := exec.CommandContext(ctx, o.Out, name)
				cmd.Dir = o.Input // tests find their files beside them, as in Go
				var probe bytes.Buffer
				cmd.Stdout, cmd.Stderr = &probe, &probe
				cmd.WaitDelay = time.Second
				probeErr := cmd.Run()
				r.timedOut = ctx.Err() != nil
				cancel()
				probeOut := probe.String()
				r.out = stripProtocol(probeOut)
				r.failed = probeErr != nil
				if !hasBegin(probeOut) || r.timedOut {
					return
				}

				doneLine, hasDone := parseDone(probeOut)
				seed := seedForAttempts(t)
				switch {
				case hasDone && doneLine.fail:
					a := run(doneLine.draws, seed)
					if a.failed && !a.timedOut {
						shrinkFrom(doneLine.draws, a.signature, seed, 1)
					} else {
						r.failed = true
						r.note = fmt.Sprintf("    note: did not reproduce under ALLOY_SCHED_SEED=%d\n", seed)
					}
				case hasDone:
					if probeErr != nil {
						return // failed outside the check
					}
					for i := 0; i < inputs; i++ {
						tape := searchTape(seed, i)
						a := run(tape, seed)
						if a.timedOut {
							r.failed = true
							r.timedOut = true
							r.out = stripProtocol(a.output)
							return
						}
						if !a.failed {
							continue
						}
						base := tape
						if a.hasDone {
							base = a.draws
						}
						shrinkFrom(base, a.signature, seed, i+1)
						return
					}
				default:
					// The check began, then panicked before done.
					a := run(nil, seed)
					if a.failed && !a.timedOut {
						shrinkFrom(nil, a.signature, seed, 1)
					}
				}
			}(results[i], name)
		}
	}()
	ok := true
	for i, name := range names {
		if t.Verbose {
			fmt.Fprintf(o.Stdout, "=== RUN   %s\n", name)
		}
		r := results[i]
		<-r.done
		switch {
		case r.check != nil:
			ok = false
			fmt.Fprintf(o.Stdout, "--- FAIL: %s (after %d inputs, shrunk %d times)\n", name, r.check.inputs, r.check.shrunk)
			fmt.Fprint(o.Stdout, r.check.output)
			if r.check.output != "" && !strings.HasSuffix(r.check.output, "\n") {
				fmt.Fprint(o.Stdout, "\n")
			}
			fmt.Fprintf(o.Stdout, "    again: alloyc test -run %s -replay %s\n", name, r.check.token)
		case r.failed:
			ok = false
			fmt.Fprintf(o.Stdout, "--- FAIL: %s (%.2fs)\n%s", name, r.took, r.out)
			if r.note != "" {
				fmt.Fprint(o.Stdout, r.note)
			}
			if r.timedOut {
				fmt.Fprintf(o.Stdout, "    stopped after %s\n", t.Timeout)
			}
		case t.Verbose:
			fmt.Fprintf(o.Stdout, "%s--- PASS: %s (%.2fs)\n", r.out, name, r.took)
		}
	}
	return ok
}
