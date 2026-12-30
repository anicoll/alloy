package driver

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/hir"
	"github.com/anicoll/alloy/mir"
	"github.com/anicoll/alloy/types"
)

// A test program is started as a worker, which runs the tests it is told to
// (runtime/testrun.c has its side, and the messages). A worker is used again
// for the next test, by one test at a time.

// apart is how a test is kept from the others.
type apart int

const (
	// inCopy: the worker makes a copy of itself, which runs the test and ends.
	inCopy apart = iota
	// inProcess: a worker is started for the test and ends with it.
	inProcess
	// inGroup: the worker runs the test itself, and then others.
	inGroup
)

// ownProcess is how a test gets a process of its own. Apple advises against
// going on after fork without starting a program, so there it is a new one.
var ownProcess = func() apart {
	if runtime.GOOS == "darwin" {
		return inProcess
	}
	return inCopy
}

type worker struct {
	cmd     *exec.Cmd
	orders  io.WriteCloser
	reports *bufio.Reader
	from    *os.File
	said    *os.File
	gone    chan struct{} // closed when the process has ended
	status  syscall.WaitStatus
	turn    int // counts the tests it has run
	broken  bool
}

// pool tells apart workers that can't stand in for each other.
type pool struct {
	how  apart
	seed string // of the order of tasks in the attempts of a check, or ""
}

func (p *testPackage) startWorker(kind pool) (*worker, error) {
	theirOrders, orders, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer theirOrders.Close()
	reports, theirReports, err := os.Pipe()
	if err != nil {
		orders.Close()
		return nil, err
	}
	defer theirReports.Close()
	// What it says before the first test, which has a file of its own.
	said, err := os.CreateTemp(p.tmp, "worker")
	if err != nil {
		orders.Close()
		reports.Close()
		return nil, err
	}
	w := &worker{cmd: exec.Command(p.o.Out, p.tmp), orders: orders, reports: bufio.NewReader(reports), from: reports, said: said, gone: make(chan struct{})}
	w.cmd.Stdout, w.cmd.Stderr = said, said
	w.cmd.Dir = p.o.Input // tests find their files beside them, as in Go
	w.cmd.Env = os.Environ()
	if kind.seed != "" {
		w.cmd.Env = append(w.cmd.Env, "ALLOY_SCHED_SEED="+kind.seed)
	} else if p.t.Orders > 0 {
		w.cmd.Env = append(w.cmd.Env, "ALLOY_SCHED_SEED=1") // each test is told its own
	}
	if p.o.Sanitize == "thread" {
		// It waits a second at the end for threads that still run. No task does.
		w.cmd.Env = append(w.cmd.Env, "TSAN_OPTIONS=atexit_sleep_ms=0 "+os.Getenv("TSAN_OPTIONS"))
	}
	w.cmd.ExtraFiles = []*os.File{theirOrders, theirReports}
	w.cmd.SysProcAttr = ownGroup
	if err := groups.start(w.cmd); err != nil {
		orders.Close()
		reports.Close()
		said.Close()
		return nil, err
	}
	go func() {
		_ = w.cmd.Wait()
		w.status, _ = w.cmd.ProcessState.Sys().(syscall.WaitStatus)
		// The reports end with the process, unless a daemon that C code made has the
		// pipe too.
		_ = w.from.SetReadDeadline(time.Now().Add(time.Second))
		close(w.gone)
	}()
	return w, nil
}

// end waits for the worker, which ends when there are no more orders.
func (w *worker) end() syscall.WaitStatus {
	w.orders.Close()
	<-w.gone
	w.from.Close()
	w.said.Close()
	groups.remove(w.cmd.Process.Pid)
	return w.status
}

// worker takes a worker of the kind that is idle, or starts one.
func (p *testPackage) worker(kind pool) (w *worker, isNew bool, err error) {
	p.mu.Lock()
	if n := len(p.idle[kind]); n > 0 {
		w := p.idle[kind][n-1]
		p.idle[kind] = p.idle[kind][:n-1]
		p.mu.Unlock()
		return w, false, nil
	}
	p.mu.Unlock()
	w, err = p.startWorker(kind)
	return w, true, err
}

// file names a file or directory of a test.
func (p *testPackage) file(r *testResult, ext string) string {
	return filepath.Join(p.tmp, fmt.Sprint(r.number, ext))
}

// run runs one test, in all the orders of tasks that were asked for or until it
// fails in one. One that calls t.Check is run many times (see property.go).
func (p *testPackage) run(r *testResult) {
	defer close(r.done)
	if r.replay != "" {
		p.replay(r)
		return
	}
	if p.t.Orders > 0 {
		r.order = 1
	}
	for ; ; r.order++ {
		p.runOnce(r)
		if r.seen.began {
			switch {
			case !r.stopped:
				p.search(r)
			case !r.seen.done:
				seed := seedForAttempts(p.t)
				if p.t.Orders > 0 {
					seed = uint64(r.order)
				}
				hung(r, seed, 1)
			}
			return
		}
		if r.failed || r.skip || !r.choice || r.order == p.t.Orders {
			return
		}
		// The next run is another one also for what it does before t.Lock.
		if f, err := os.OpenFile(p.file(r, ".use"), os.O_WRONLY|os.O_APPEND, 0); err == nil {
			_, _ = f.WriteString("N\x00")
			f.Close()
		}
	}
}

// runOnce runs a test, or the attempt of its check that r holds.
func (p *testPackage) runOnce(r *testResult) {
	os.Remove(p.file(r, ".out"))
	r.failed, r.skip, r.stopped, r.why, r.waited = false, false, false, "", 0
	r.choice = true // unless the test says otherwise
	if !groups.enter() {
		r.failed, r.why = true, errStopping.Error()
		return
	}
	defer groups.leave()
	began := time.Now()
	kind := pool{how: r.apart}
	if r.attempt != nil {
		if kind.how == inGroup { // it ends in the middle of the test
			kind.how = ownProcess()
		}
		if r.attempt.order == 0 {
			kind.seed = strconv.FormatUint(r.attempt.seed, 10)
		}
	}
	for {
		w, isNew, err := p.worker(kind)
		if err != nil {
			r.failed, r.why = true, err.Error()
			return
		}
		limit := p.t.Timeout
		if r.attempt != nil {
			limit = r.attempt.limit
		}
		started := w.run(r, kind.how, limit, p.places)
		if !w.broken && kind.how != inProcess {
			p.mu.Lock()
			p.idle[kind] = append(p.idle[kind], w)
			p.mu.Unlock()
		}
		if started || isNew {
			break
		}
		// The test before it has broken the worker.
	}
	r.took += time.Since(began) - r.waited
	out, _ := os.ReadFile(p.file(r, ".out"))
	r.out = string(out)
	removeAll(p.file(r, ""))
}

// removeAll removes a directory, also if a test has made parts of it read-only.
func removeAll(dir string) {
	if os.RemoveAll(dir) == nil {
		return
	}
	_ = filepath.WalkDir(dir, func(path string, e fs.DirEntry, err error) error {
		if e != nil && e.IsDir() {
			_ = os.Chmod(path, 0o700) // before it is read
		}
		return nil
	})
	_ = os.RemoveAll(dir)
}

// run has the worker run a test and waits for what becomes of it. It says whether
// the worker has begun to.
func (w *worker) run(r *testResult, how apart, limit time.Duration, places *places) (started bool) {
	letter := map[apart]rune{inCopy: 'c', inProcess: 'p', inGroup: 'g'}[how]
	tape := "-"
	if r.attempt != nil {
		tape = r.attempt.input
	}
	w.turn++
	r.seen = checkRun{}
	var status syscall.WaitStatus
	var stop *stopper
	returned, ended, left, waited := false, false, false, false
	order := r.order
	if r.attempt != nil {
		order = r.attempt.order // or 0, and the worker has the seed
	}
	_, err := fmt.Fprintf(w.orders, "%c %d %d %d %s\n", letter, r.number, w.turn, order, tape)
	for err == nil && !ended {
		var line string
		if line, err = w.reports.ReadString('\n'); err != nil {
			break
		}
		f := strings.Fields(line)
		if len(f) != 3 || len(f[0]) != 1 || f[1] != strconv.Itoa(w.turn) {
			continue // not from this test, or not from us at all
		}
		what := f[0][0]
		if what == 'D' {
			if v, err := strconv.ParseUint(f[2], 10, 64); err == nil {
				r.seen.draws = append(r.seen.draws, v)
			}
			continue
		}
		x, bad := strconv.Atoi(f[2])
		if bad != nil {
			continue
		}
		switch what {
		case 'B':
			r.seen.began = true
		case 'F':
			b := make([]byte, max(x, 0))
			if _, err = io.ReadFull(w.reports, b); err != nil {
				break
			}
			r.seen.failedIn = true
			r.seen.place, r.seen.said, _ = strings.Cut(string(b), "\x00")
		case 'V':
			msg := make([]byte, max(x, 0))
			if _, err = io.ReadFull(w.reports, msg); err != nil {
				break
			}
			r.seen.done, r.seen.fail, r.seen.msg = true, x >= 0, string(msg)
		case 'S':
			if stop == nil && x > 1 {
				stop = stopAfter(x, limit)
			}
		case 'R':
			returned, r.failed, r.skip, r.choice = true, x&3 == 1, x&3 == 2, x&4 != 0
		case 'W':
			if stop == nil || waited || x < 0 || x > 4000 {
				continue // not from us
			}
			waited = true
			names := make([]byte, x)
			if _, err = io.ReadFull(w.reports, names); err != nil {
				break
			}
			h := &hold{names: strings.Split(string(names), "\x00"), alone: x == 0}
			h.names = h.names[:len(h.names)-1] // each has a zero byte after it
			// It may hold them from another attempt.
			if before := r.hold; before == nil || h.alone != before.alone || !slices.Equal(h.names, before.names) {
				began := time.Now()
				stop.pause()
				goOn := make(chan struct{})
				h.goOn = func() { close(goOn) }
				r.hold = h
				places.wait(h, before)
				<-goOn
				stop.goOn()
				r.waited = time.Since(began)
			}
			io.WriteString(w.orders, "! 0 0 0 -\n") // if the test has ended meanwhile, what follows says so
		case 'E', 'L':
			ended, left, status = true, what == 'L', waitStatus(x)
		}
	}
	if !ended { // the test took the worker with it
		w.broken = true
	}
	if w.broken || how == inProcess {
		if s := w.end(); w.broken {
			status = s
		} else if returned && !r.failed && (s.Signaled() || s.ExitStatus() != 0) {
			r.failed, r.why = true, "the test program failed at its end" // a sanitizer does that
		}
	}
	stopped := stop.done()
	if pid := w.cmd.Process.Pid; w.broken {
		_ = kill(-pid, syscall.SIGKILL)
	} else if how == inProcess && runtime.GOOS != "linux" { // there, it has looked itself
		left = leftBehind(pid) || left
	}
	switch {
	case stopped:
		r.failed, r.stopped, r.why = true, true, fmt.Sprintf("stopped after %s", limit)
	case !returned:
		r.failed = true
		if stop == nil {
			said, _ := os.ReadFile(w.said.Name())
			r.why = "the test program doesn't start:\n" + string(said)
		} else if status.Signaled() {
			r.why = "killed by a signal: " + status.Signal().String()
		} else if status.ExitStatus() == 0 { // with _exit; the test program tells of others
			r.why = "the test ended the program before it returned"
		}
	case left:
		r.failed, r.why = true, "the test left a program running, which was stopped"
	}
	return stop != nil
}

// leftBehind stops the programs that a test in a worker of its own has started
// and not waited for, and says whether there were any.
func leftBehind(group int) bool {
	// One that is just ending still counts, so look again a little later.
	for range 10 {
		if kill(-group, 0) != nil {
			return false
		}
		time.Sleep(10 * time.Millisecond)
	}
	_ = kill(-group, syscall.SIGKILL)
	return true
}

// stopper ends a test that takes too long.
type stopper struct {
	mu          sync.Mutex
	pid         int
	timer       *time.Timer
	since       time.Time
	left        time.Duration // of the limit, at since
	fired, over bool
}

// stopAfter asks process pid after d to print what it has and end. If it
// doesn't, it is killed, and what it started with it.
func stopAfter(pid int, d time.Duration) *stopper {
	groups.add(pid)
	s := &stopper{pid: pid, since: time.Now(), left: d}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.timer = time.AfterFunc(d, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		switch {
		case s.over:
		case s.fired:
			_ = kill(-pid, syscall.SIGKILL)
		default:
			s.fired = true
			_ = kill(pid, syscall.SIGQUIT)
			s.timer.Reset(time.Second)
		}
	})
	return s
}

// pause stops the clock while the test waits for others.
func (s *stopper) pause() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.fired {
		s.timer.Stop()
		s.left -= time.Since(s.since)
	}
}

func (s *stopper) goOn() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.fired {
		s.since = time.Now()
		s.timer.Reset(max(s.left, 0))
	}
}

// done is called when the process has ended, and says whether it was stopped.
func (s *stopper) done() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.over = true
	s.timer.Stop()
	groups.remove(s.pid)
	return s.fired
}

// processGroups are those of the tests that run now. They aren't the
// terminal's, so an interrupt has to be passed on.
type processGroups struct {
	mu       sync.Mutex
	pids     map[int]int
	tests    int // that run
	stopping bool
}

var groups = processGroups{pids: map[int]int{}}

var errStopping = errors.New("alloyc was told to stop")

// start starts a program, unless all are to stop.
func (g *processGroups) start(cmd *exec.Cmd) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.stopping {
		return errStopping
	}
	err := cmd.Start()
	if err == nil {
		g.pids[cmd.Process.Pid]++
	}
	return err
}

func (g *processGroups) add(pid int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.pids[pid]++
	if g.stopping {
		_ = kill(-pid, syscall.SIGKILL)
	}
}

func (g *processGroups) remove(pid int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.pids[pid]--; g.pids[pid] == 0 {
		delete(g.pids, pid)
	}
}

// enter says whether a test may begin. If so, call leave after it.
func (g *processGroups) enter() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.stopping {
		g.tests++
	}
	return !g.stopping
}

func (g *processGroups) leave() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.tests--
}

// stop stops all tests, and lets no other begin. It returns when they are gone.
func (g *processGroups) stop() {
	for range 1000 {
		g.mu.Lock()
		g.stopping = true
		for pid := range g.pids {
			_ = kill(-pid, syscall.SIGKILL)
		}
		over := g.tests == 0
		g.mu.Unlock()
		if over {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// onInterrupt stops the tests and removes dir if alloyc is told to end, and then
// lets it end by the signal. Call the result when no test runs any more.
func onInterrupt(dir string) (stop func()) {
	ch := make(chan os.Signal, 1)
	for _, sig := range []os.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGQUIT, syscall.SIGPIPE} {
		if !signal.Ignored(sig) {
			signal.Notify(ch, sig)
		}
	}
	over := make(chan struct{})
	go func() {
		select {
		case <-over:
		case sig := <-ch:
			groups.stop()
			// A build may still write there.
			for range 100 {
				removeAll(dir)
				if _, err := os.Lstat(dir); err != nil {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			signal.Reset(sig)
			_ = kill(os.Getpid(), sig.(syscall.Signal))
		}
	}()
	return func() {
		signal.Stop(ch)
		close(over)
	}
}

// tiesUp are the functions of the runtime that change something for the whole
// process.
var tiesUp = map[string]bool{
	"rt_chdir": true, "rt_chan_signal": true, "rt_signal_ignore": true, "rt_signal_reset": true,
	"rt_spawn": true, "rt_kill": true, "rt_log_set_level": true,
	"rt_getpid": true, // tests use it to make names that no other has
}

// loners finds the tests that could leave something in their process that the
// next one would notice: they can get to a C function of the program's own, which
// may keep anything, or to one of tiesUp. It errs on their side: a function that
// is only mentioned counts, so do all methods of a value that is made into an
// interface value, and drop methods, which no code names, are everyone's.
func loners(p *mir.Program, names []string) map[string]bool {
	mentions := map[*mir.Func][]string{}
	var drops []string
	for _, f := range p.Funcs {
		if strings.HasSuffix(f.Sym, ".drop") && !strings.HasPrefix(f.Pos.File, "std/") {
			drops = append(drops, f.Sym)
		}
	}
	of := func(f *mir.Func) []string {
		if m, ok := mentions[f]; ok {
			return m
		}
		var m []string
		for _, b := range f.Blocks {
			for _, s := range b.Stmts {
				if a, ok := s.(*mir.Assign); ok {
					m = append(m, methods(p, a.X)...)
				}
				symbols(p, reflect.ValueOf(s), &m)
			}
		}
		mentions[f] = m
		return m
	}
	alone := map[string]bool{}
	for _, name := range names {
		seen := map[string]bool{}
		queue := append([]string{"main.__run_" + name}, drops...)
		if p.BySym[queue[0]] == nil {
			alone[name] = true // it has been inlined, or is called something else
			continue
		}
		for i := 0; i < len(queue) && !alone[name]; i++ {
			f := p.BySym[queue[i]]
			if f == nil {
				continue
			}
			if f.Extern {
				// The compiler's own calls have no position.
				alone[name] = tiesUp[f.Sym] || f.Pos.File != "" && !strings.HasPrefix(f.Pos.File, "std/")
				continue
			}
			for _, sym := range of(f) {
				if !seen[sym] {
					seen[sym] = true
					queue = append(queue, sym)
				}
			}
		}
	}
	return alone
}

// methods lists those that x puts within reach by naming a method table.
func methods(p *mir.Program, x mir.Rvalue) (out []string) {
	in, ok := x.(*mir.Intrinsic)
	if !ok {
		return nil
	}
	table := 0
	switch in.Op {
	case hir.IfaceMake, hir.IfaceRef:
		table = 1
	case hir.VTablePtr:
	default:
		return nil
	}
	if n, ok := in.Args[table].Const.(int64); ok {
		return p.VTables[n].Methods
	}
	for _, t := range p.VTables {
		out = append(out, t.Methods...)
	}
	return out
}

var (
	typeOfType = reflect.TypeFor[*types.Type]()
	typeOfPos  = reflect.TypeFor[ast.Pos]()
)

// symbols collects the functions of the program that a statement names in any
// way.
func symbols(p *mir.Program, v reflect.Value, out *[]string) {
	switch v.Kind() {
	case reflect.String:
		if s := v.String(); p.BySym[s] != nil {
			*out = append(*out, s)
		}
	case reflect.Pointer, reflect.Interface:
		if !v.IsNil() && v.Type() != typeOfType {
			symbols(p, v.Elem(), out)
		}
	case reflect.Struct:
		if v.Type() == typeOfPos {
			return
		}
		for i := range v.NumField() {
			symbols(p, v.Field(i), out)
		}
	case reflect.Slice, reflect.Array:
		for i := range v.Len() {
			symbols(p, v.Index(i), out)
		}
	}
}
