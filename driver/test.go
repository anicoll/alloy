package driver

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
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

	Parallel  int           // how many builds and tests may run at once
	Bench     string        // run the benchmarks whose name contains this; "." is all, "" none
	BenchTime time.Duration // how long to time each benchmark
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
	sort.Strings(names)
	sort.Strings(benches)
	// A worker gets two arguments, its own name and a directory, and is told what to
	// run (see testworker.go). A benchmark is run by name.
	var tests, benchCases, runs strings.Builder
	for i, n := range names {
		fmt.Fprintf(&tests, "\t\tcase %d:\n\t\t\t__run_%s()\n", i, n)
		fmt.Fprintf(&runs, "\nfunc __run_%s() {\n\tt := testing.T{}\n\t%s(t)\n\ttesting.RunEnd(t)\n}\n", n, n)
	}
	for _, n := range benches {
		fmt.Fprintf(&benchCases, "\tcase %q:\n\t\ttesting.RunBenchmark(args[1], args[2], %s)\n", n, n)
	}
	src := "package main\n\nfunc main() {}\n"
	if len(names)+len(benches) > 0 {
		src = "package main\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\nfunc main() {\n\targs := os.Args()\n" +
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
// a process of its own, or with t.Group in one that it takes turns on. Builds and tests take turns on t.Parallel places, so
// that one package's tests run while others are still being compiled. The
// reports come in the order of dirs. Test reports whether nothing failed.
func Test(dirs []string, o Options, t TestOptions) bool {
	tmp, err := os.MkdirTemp("", "alloyc")
	if err != nil {
		fmt.Fprintln(o.Stderr, "alloyc:", err)
		return false
	}
	t.Parallel = max(t.Parallel, 1)
	places := &places{free: t.Parallel}
	pkgs := make([]*testPackage, len(dirs))
	for i, dir := range dirs {
		p := &testPackage{o: o, t: t, places: places, tmp: filepath.Join(tmp, fmt.Sprint(i)), built: make(chan struct{}), done: make(chan struct{})}
		p.o.Input, p.o.Stdout, p.o.Stderr = dir, &p.errs, &p.errs
		pkgs[i] = p
		places.enter(build, func() { p.build(); places.leave() })
	}
	clean := func() { os.RemoveAll(tmp) }
	defer clean()
	defer onInterrupt(clean)()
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
	waiting [2][]func()
}

const (
	build = 1
	test  = 0
)

// enter runs f, which ends with leave, on a goroutine of its own once there is
// a place for it.
func (p *places) enter(kind int, f func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.free == 0 {
		p.waiting[kind] = append(p.waiting[kind], f)
		return
	}
	p.free--
	go f()
}

func (p *places) leave() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for kind, w := range p.waiting {
		if len(w) > 0 {
			p.waiting[kind] = w[1:]
			go w[0]()
			return
		}
	}
	p.free++
}

// testPackage is one package whose tests are built and run.
type testPackage struct {
	o       Options
	t       TestOptions
	places  *places
	tmp     string
	errs    bytes.Buffer  // what the build printed
	err     error         // why it failed
	built   chan struct{} // closed when results is filled in
	results []*testResult // in the order of their names
	left    atomic.Int32  // how many haven't finished
	loners  map[string]bool
	mu      sync.Mutex
	idle    [inGroup + 1][]*worker
	began   time.Time
	took    time.Duration
	done    chan struct{} // closed when nothing of it runs any more
}

type testResult struct {
	name   string
	number int
	apart  apart
	out    []byte
	failed bool
	why    string // if the test didn't say
	took   time.Duration
	done   chan struct{}
}

func (p *testPackage) build() {
	p.began = time.Now()
	p.err = p.compile()
	if p.err == nil {
		for i, name := range p.o.testNames {
			if !strings.Contains(name, p.t.Run) {
				continue
			}
			r := &testResult{name: name, number: i, apart: ownProcess(), done: make(chan struct{})}
			if p.t.Group && !p.loners[name] {
				r.apart = inGroup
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
			p.places.leave()
			if p.left.Add(-1) == 0 {
				p.finish()
			}
		})
	}
}

func (p *testPackage) finish() {
	for _, ws := range p.idle {
		for _, w := range ws {
			w.end()
		}
	}
	p.took = time.Since(p.began)
	close(p.done)
}

func (p *testPackage) compile() error {
	if err := os.Mkdir(p.tmp, 0o700); err != nil {
		return err
	}
	o := &p.o
	o.Out, o.Emit, o.tests = filepath.Join(p.tmp, "tests"), "", true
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
	for _, r := range p.results {
		if p.t.Verbose {
			fmt.Fprintf(stdout, "=== RUN   %s\n", r.name)
		}
		<-r.done
		switch {
		case r.failed:
			ok = false
			fmt.Fprintf(stdout, "--- FAIL: %s (%.2fs)\n%s", r.name, r.took.Seconds(), r.out)
			if r.why != "" {
				fmt.Fprintf(stdout, "    %s\n", r.why)
			}
		case p.t.Verbose:
			fmt.Fprintf(stdout, "%s--- PASS: %s (%.2fs)\n", r.out, r.name, r.took.Seconds())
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
	fmt.Fprintf(stdout, "%s\t%s\t%.2fs%s\n", word, p.o.Input, p.took.Seconds(), note)
	return ok, ran
}
