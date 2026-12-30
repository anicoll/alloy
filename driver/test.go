package driver

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/anicoll/alloy/ast"
)

// TestOptions says which tests to run and how much to print.
type TestOptions struct {
	Run     string // only tests whose name contains this
	Verbose bool
	Timeout time.Duration // per test
	Group   bool          // tests may share a process, one after another
	Orders  int           // run each test in up to so many orders of its tasks

	Parallel  int           // how many builds and tests may run at once
	Bench     string        // run the benchmarks whose name contains this; "." is all, "" none
	BenchTime time.Duration // how long to time each benchmark

	Inputs int    // tapes to try for each property check; below 1 means 100
	Replay string // token from a failing check; replay it instead of searching
	Seed   uint64 // scheduler seed recorded in tokens, unless ALLOY_SCHED_SEED is set

	// OptGiven keeps Options.Opt as it is. Without it a level of 0 is the
	// default, and a package that calls t.MaxAllocs is built with -O1.
	OptGiven bool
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

// testMain gives the main package a main that runs the test or benchmark named
// by its first argument. The program's own main is kept under another name, so
// that what only it uses stays used. Each test is called from a small function
// of its own: the borrow checker's time grows faster than a function's size.
// Tests of a std package loaded from disk (a white-box _test.alloy beside its
// sources) run qualified, as P.TestX. A test name declared in both packages
// produces a duplicate function.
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
	qualified := map[string]string{} // the calls of white-box tests
	for _, n := range append(slices.Clone(wbNames), wbBenches...) {
		qualified[n] = l.stdPkg + "." + n
	}
	call := func(n string) string { return cmp.Or(qualified[n], n) }
	names, benches = append(names, wbNames...), append(benches, wbBenches...)
	sort.Strings(names)
	sort.Strings(benches)
	// A worker gets two arguments, its own name and a directory, and is told what to
	// run (see testworker.go). A benchmark is run by name.
	var tests, benchCases, runs strings.Builder
	for i, n := range names {
		fmt.Fprintf(&tests, "\t\tcase %d:\n\t\t\t__run_%s()\n", i, n)
		fmt.Fprintf(&runs, "\nfunc __run_%s() {\n\tt := testing.RunBegin()\n\t%s(t)\n\ttesting.RunEnd(t)\n}\n", n, call(n))
	}
	for _, n := range benches {
		fmt.Fprintf(&benchCases, "\tcase %q:\n\t\ttesting.RunBenchmark(args[1], args[2], %s)\n", n, call(n))
	}
	src := "package main\n\nfunc main() {}\n"
	if len(names)+len(benches) > 0 {
		imports := "\t\"os\"\n\t\"testing\"\n"
		// The white-box package, when it has tests to call. "os" and "testing" are
		// imported already under their own names.
		if len(qualified) > 0 && l.stdImp != "os" && l.stdImp != "testing" {
			name := ""
			if path.Base(l.stdImp) != l.stdPkg {
				name = l.stdPkg + " "
			}
			imports += fmt.Sprintf("\t%s%q\n", name, l.stdImp)
		}
		src = "package main\n\nimport (\n" + imports + ")\n\nfunc main() {\n\targs := os.Args()\n" +
			"\tfor len(args) == 2 {\n\t\tn := testing.RunNext()\n\t\tif n < 0 {\n\t\t\treturn\n\t\t}\n\t\tswitch n {\n" + tests.String() + "\t\t}\n\t}\n" +
			"\tswitch args[1] {\n" + benchCases.String() + "\t}\n}\n" + runs.String()
	}
	l.in.User[""] = append(l.in.User[""], l.parse(filepath.Join(input, "alloyc_test_main.alloy"), []byte(src)))
	return names, benches, nil
}

// isTestName reports whether name is prefix followed by something that doesn't
// start in lower case, as in Go: TestX and Test_x, not Testimony.
func isTestName(name, prefix string) bool {
	rest, ok := strings.CutPrefix(name, prefix)
	r, _ := utf8.DecodeRuneInString(rest)
	return ok && !unicode.IsLower(r)
}

// Test builds the package in each directory with its tests and runs each test in
// a process of its own, or with t.Group in one that it takes turns on. Builds and
// tests take turns on t.Parallel places, so that one package's tests run while
// others are still being compiled. The reports come in the order of dirs. Test
// reports whether nothing failed.
func Test(dirs []string, o Options, t TestOptions) bool {
	replayOf := "" // the test the token is of
	if t.Replay != "" {
		var err error
		if replayOf, _, _, err = DecodeToken(t.Replay); err != nil {
			fmt.Fprintln(o.Stderr, "alloyc:", err)
			return false
		}
	}
	tmp, err := os.MkdirTemp("", "alloyc")
	if err != nil {
		fmt.Fprintln(o.Stderr, "alloyc:", err)
		return false
	}
	t.Parallel = max(t.Parallel, 1)
	places := &places{free: t.Parallel, held: map[string]bool{}}
	pkgs := make([]*testPackage, len(dirs))
	for i, dir := range dirs {
		p := &testPackage{o: o, t: t, places: places, replayOf: replayOf, tmp: filepath.Join(tmp, fmt.Sprint(i)), idle: map[pool][]*worker{}, built: make(chan struct{}), done: make(chan struct{})}
		p.o.Input, p.o.Stdout, p.o.Stderr = dir, &p.errs, &p.errs
		pkgs[i] = p
		places.enter(build, func() { p.build(); places.leave(nil) })
	}
	defer removeAll(tmp)
	defer onInterrupt(tmp)()
	defer func() {
		for _, p := range pkgs {
			<-p.done
		}
	}()
	if t.Bench != "" { // a benchmark has the machine to itself
		for _, p := range pkgs {
			<-p.done
		}
	}
	ok, ran := true, 0
	for _, p := range pkgs {
		good, n := p.report(o.Stdout, o.Stderr)
		ok = ok && good
		ran += n
	}
	if t.Parallel > 1 {
		for _, p := range pkgs {
			<-p.done
		}
		if reportClashes(o.Stdout, pkgs, tmp) {
			ok = false
		}
		if !ok {
			tryAlone(o.Stdout, pkgs)
		}
	}
	if ran == 0 && ok && t.Replay != "" {
		fmt.Fprintf(o.Stderr, "alloyc: the replay token is of %s, and no test of that name is to be run\n", replayOf)
		return false
	}
	if ran == 0 && ok && len(dirs) > 0 && (t.Run != "" || t.Bench != "" && t.Bench != ".") {
		fmt.Fprintf(o.Stderr, "alloyc: no test or benchmark has a name that was asked for\n")
		return false
	}
	return ok
}

// places lets a limited number of builds and tests run at once. Tests go first:
// their package is nearer to being finished.
type places struct {
	mu      sync.Mutex
	free    int
	busy    int         // how many run
	starts  [2][]func() // that wait for a place, by kind
	held    map[string]bool
	waiting []*hold // tests that wait for names
	last    []*hold // tests that wait to be alone
	alone   bool    // one of those runs
}

const (
	test  = 0
	build = 1

	maxWaiting = 64
)

// hold is what a test has asked for, with t.Lock or t.Alone.
type hold struct {
	names []string
	alone bool
	goOn  func()
}

// enter runs f on a goroutine of its own once there is a place for it. f gives
// the place back with leave.
func (p *places) enter(kind int, f func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.starts[kind] = append(p.starts[kind], f)
	p.next()
}

// leave gives back a place, and what the test there has held.
func (p *places) leave(h *hold) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.giveUp(h)
	p.next()
}

func (p *places) giveUp(h *hold) {
	p.free++
	p.busy--
	if h != nil {
		for _, n := range h.names {
			delete(p.held, n)
		}
		if h.alone {
			p.alone = false
		}
	}
}

// wait gives the place of a test to others, with what it held before, and calls
// h.goOn when the test has what it asks for now, and a place again.
func (p *places) wait(h, before *hold) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.giveUp(before)
	switch {
	case !h.alone:
		p.waiting = append(p.waiting, h)
	case p.busy == 0: // it is alone already
		p.takeAlone(h)
		return
	default:
		p.last = append(p.last, h)
	}
	p.next()
}

func (p *places) take() {
	p.free--
	p.busy++
}

func (p *places) takeAlone(h *hold) {
	p.alone = true
	p.take()
	h.goOn()
}

// next lets go on what can.
func (p *places) next() {
	if p.alone {
		return
	}
	p.waiting = slices.DeleteFunc(p.waiting, func(h *hold) bool {
		if p.free == 0 || slices.ContainsFunc(h.names, func(n string) bool { return p.held[n] }) {
			return false
		}
		for _, n := range h.names {
			p.held[n] = true
		}
		p.take()
		h.goOn()
		return true
	})
	for kind := range p.starts {
		// A test that waits has a process and its pipes, so not too many may.
		for p.free > 0 && len(p.starts[kind]) > 0 && (kind == build || len(p.waiting)+len(p.last) < maxWaiting) {
			f := p.starts[kind][0]
			p.starts[kind] = p.starts[kind][1:]
			p.take()
			go f()
		}
	}
	// Whoever wants to be alone comes last, so that the CPUs are never left idle
	// for it before that.
	if p.busy == 0 && len(p.last) > 0 {
		h := p.last[0]
		p.last = p.last[1:]
		p.takeAlone(h)
	}
}

// testPackage is one package whose tests are built and run.
type testPackage struct {
	replayOf string // the one test to run, if a replay token names it
	o        Options
	t        TestOptions
	places   *places
	tmp      string
	errs     bytes.Buffer  // what the build printed
	err      error         // why it failed
	built    chan struct{} // closed when results is filled in
	results  []*testResult // in the order of their names
	left     atomic.Int32  // how many haven't finished
	loners   map[string]bool
	mu       sync.Mutex
	idle     map[pool][]*worker
	began    time.Time
	took     time.Duration
	done     chan struct{} // closed when nothing of it runs any more
}

type testResult struct {
	name    string
	number  int
	apart   apart
	out     string
	hold    *hold // what it has asked for
	failed  bool
	skip    bool
	why     string        // if the test didn't say
	stopped bool          // by the time limit
	replay  string        // the token of the attempt of its property check to run
	attempt *attempt      // that runs now
	check   *checkFailure // how that failed
	seen    checkRun      // what it has told of the check of the last run
	order   int           // the seed of its task order, from 1; 0 if none was asked for
	choice  bool          // its tasks could have run in another order
	took    time.Duration
	waited  time.Duration // for what it holds, not in took
	done    chan struct{}
}

func (p *testPackage) build() {
	p.began = time.Now()
	p.err = p.compile()
	if p.err == nil {
		for i, name := range p.o.testNames {
			if !strings.Contains(name, p.t.Run) || p.t.Replay != "" && name != p.replayOf {
				continue
			}
			r := &testResult{name: name, number: i, apart: ownProcess(), replay: p.t.Replay, done: make(chan struct{})}
			if p.t.Group && !p.loners[name] {
				r.apart = inGroup
			}
			if p.o.Sanitize != "" {
				r.apart = inProcess // it reports when the program ends
			}
			p.results = append(p.results, r)
		}
	}
	p.left.Store(int32(len(p.results)))
	if len(p.results) == 0 {
		p.finish()
	}
	close(p.built)
	for _, r := range p.results {
		p.places.enter(test, func() {
			p.run(r)
			p.places.leave(r.hold)
			if p.left.Add(-1) == 0 {
				p.finish()
			}
		})
	}
}

func (p *testPackage) endWorkers() {
	for i, ws := range p.idle {
		for _, w := range ws {
			w.end()
		}
		p.idle[i] = nil
	}
}

func (p *testPackage) finish() {
	p.endWorkers()
	p.took = time.Since(p.began)
	close(p.done)
}

func (p *testPackage) compile() error {
	if err := os.Mkdir(p.tmp, 0o700); err != nil {
		return err
	}
	o := &p.o
	o.Out, o.Emit, o.tests, o.countAllocs = filepath.Join(p.tmp, "tests"), "", true, true
	o.raiseForAllocs = !p.t.OptGiven && o.Opt == 0
	clock := &timer{on: o.Time, w: o.Stderr, last: time.Now()}
	prog, err := frontend(o, clock, stageAll)
	if err != nil {
		return err
	}
	if p.t.Group {
		p.loners = loners(prog, o.testNames)
	}
	return backend(o, clock, prog)
}

// again is the command that runs a test in the same order of tasks, or the attempt
// of its check that failed.
func (p *testPackage) again(r *testResult) string {
	flags := ""
	// A level that was raised for MaxAllocs is raised again without a flag.
	if !p.o.raisedForAllocs && (p.o.Opt != 0 || p.t.OptGiven) {
		flags += fmt.Sprintf(" -O%d", p.o.Opt)
	}
	if p.o.Sanitize != "" {
		flags += " -sanitize=" + p.o.Sanitize
	}
	dir := p.o.Input
	if strings.ContainsFunc(dir, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("/._-+", r)
	}) {
		dir = "'" + strings.ReplaceAll(dir, "'", `'\''`) + "'" // for a shell
	}
	if r.check != nil {
		return fmt.Sprintf("alloyc test%s -run %s -replay %s %s", flags, r.name, r.check.token, dir)
	}
	return fmt.Sprintf("ALLOY_SCHED_SEED=%d alloyc test%s -run %s %s", r.order, flags, r.name, dir)
}

// report prints the package's results as they come, and says whether all is
// well and how many tests and benchmarks were run.
func (p *testPackage) report(stdout, stderr io.Writer) (ok bool, ran int) {
	<-p.built
	_, _ = stderr.Write(p.errs.Bytes())
	if p.err != nil {
		if !errors.Is(p.err, ErrDiagnostics) {
			fmt.Fprintln(stderr, "alloyc:", p.err)
		}
		fmt.Fprintf(stdout, "FAIL\t%s [build failed]\n", p.o.Input)
		return false, 0
	}
	ok = true
	skipped := 0
	for _, r := range p.results {
		if p.t.Verbose {
			fmt.Fprintf(stdout, "=== RUN   %s\n", r.name)
		}
		<-r.done
		switch {
		case r.check != nil:
			ok = false
			r.check.report(stdout, r.name, p.again(r))
		case r.failed:
			ok = false
			fmt.Fprintf(stdout, "--- FAIL: %s (%.2fs)\n%s", r.name, r.took.Seconds(), r.out)
			if r.why != "" {
				fmt.Fprintf(stdout, "    %s\n", r.why)
			}
			if r.order > 0 && r.choice {
				fmt.Fprintf(stdout, "    in task order %d; to see it again: %s\n", r.order, p.again(r))
			}
		case r.skip:
			skipped++
			if p.t.Verbose {
				fmt.Fprintf(stdout, "%s--- SKIP: %s (%.2fs)\n", r.out, r.name, r.took.Seconds())
			}
		case p.t.Verbose:
			orders := ""
			if r.order > 1 {
				orders = fmt.Sprintf(", %d task orders", r.order)
			}
			fmt.Fprintf(stdout, "%s--- PASS: %s (%.2fs%s)\n", r.out, r.name, r.took.Seconds(), orders)
		}
	}
	<-p.done
	ran = len(p.results)
	if p.t.Bench != "" && ok {
		began := time.Now()
		for _, name := range p.o.benchNames {
			if p.t.Bench != "." && !strings.Contains(name, p.t.Bench) {
				continue
			}
			ran++
			cmd := exec.Command(p.o.Out, name, strconv.FormatInt(p.t.BenchTime.Nanoseconds(), 10))
			cmd.Dir = p.o.Input
			// A benchmark prints as it goes, and only one runs at a time.
			cmd.Stdout, cmd.Stderr = stdout, stdout
			if err := cmd.Run(); err != nil {
				ok = false
				fmt.Fprintf(stdout, "--- FAIL: %s\n", name)
			}
		}
		p.took += time.Since(began)
	}
	word, note := "ok  ", ""
	if !ok {
		word = "FAIL"
	}
	if ran == 0 {
		note = " [no tests to run]"
	}
	if skipped > 0 {
		note = fmt.Sprintf(" [%d skipped]", skipped)
	}
	fmt.Fprintf(stdout, "%s\t%s\t%.2fs%s\n", word, p.o.Input, p.took.Seconds(), note)
	return ok, ran
}
