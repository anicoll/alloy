package interp

import (
	bytes0 "bytes"
	"strconv"

	"github.com/anicoll/alloy/mir"
)

// The runtime, and a cooperative scheduler: every task is a goroutine, and one
// runs at a time.

type task struct {
	wake  chan bool // of the goroutine now running for this task
	ready func() bool
	done  bool
}

type scope struct {
	tasks     []*spawned
	cancelled bool
}

type spawned struct {
	task
	fn               string
	env, result      *cell
	drop             value
	scope            *scope
	waited, released bool
}

type channel struct {
	q        []value
	cap      int64
	refs     int
	closed   bool
	drop     value
	received int
}

type coroutine struct {
	scopes                    int // task scopes open in the body
	fn                        string
	arg                       value
	in, out                   chan bool
	started, finished, inside bool
}

type scheduler struct {
	all     []*task
	current *task
	first   *task
	exit    *exit
	err     error
	stopped bool
	scopes  map[*cell]*scope
	locks   map[*cell]int // -1: held for writing
	coro    *coroutine    // the generator body running
}

func (s *scheduler) init() {
	s.scopes = map[*cell]*scope{}
	s.locks = map[*cell]int{}
}

// stop unwinds a goroutine that is no longer wanted.
type stop struct{}

func (s *scheduler) main(m *machine, f func()) {
	t := &task{wake: make(chan bool)}
	s.first, s.current = t, t
	s.all = []*task{t}
	defer func() { s.stopped = true }()
	f()
}

// next finds a task that can run: the newest first, as the real scheduler's
// run queue does, and the current one last.
func (s *scheduler) next() *task {
	ok := func(t *task) bool { return !t.done && (t.ready == nil || t.ready()) }
	for i := len(s.all) - 1; i >= 0; i-- {
		if t := s.all[i]; t != s.current && ok(t) {
			return t
		}
	}
	if ok(s.current) {
		return s.current
	}
	return nil
}

// block gives up the processor until ready holds.
func (m *machine) block(ready func() bool) {
	s := &m.sched
	self := s.current
	self.ready = ready
	t := s.next()
	if t == nil {
		m.die("all tasks are asleep - deadlock!")
	}
	if t == self {
		self.ready = nil
		return
	}
	wake := self.wake
	s.current = t
	t.wake <- true
	<-wake
	s.current = self
	self.ready = nil
	m.check()
}

// check rethrows, on the main task, what stopped another one.
func (m *machine) check() {
	if m.sched.current == m.sched.first {
		if m.sched.err != nil {
			m.rethrow()
		}
		if m.sched.exit != nil {
			panic(*m.sched.exit)
		}
	}
}

// rethrow passes on what stopped another goroutine.
func (m *machine) rethrow() {
	switch err := m.sched.err.(type) {
	case *Violation:
		panic(err)
	default:
		panic(unsupported(err.Error()))
	}
}

func (m *machine) start(t *spawned) {
	s := &m.sched
	t.wake = make(chan bool)
	s.all = append(s.all, &t.task)
	wake := t.wake
	go func() {
		<-wake
		s.current = &t.task
		err := m.guard(func() {
			env, res := pointer{cells: []*cell{t.env}, life: &life{what: "task arguments"}}, pointer{cells: []*cell{t.result}, life: &life{what: "task result"}}
			m.call(m.fn(t.fn), []value{env, res})
		})
		t.done = true
		if t.released {
			m.dropResult(t)
		}
		if v, ok := err.(*Violation); ok {
			s.err = v
		} else if err != nil && s.err == nil {
			s.err = err
		}
		// Hand over; a failure goes straight to the main task.
		next := s.next()
		if s.err != nil || s.exit != nil {
			next = s.first
		}
		if next == nil {
			s.exit = &exit{2} // deadlock
			next = s.first
		}
		s.current = next
		next.wake <- true
	}()
}

func (m *machine) dropResult(t *spawned) {
	if t.waited || t.result.v == nil {
		return
	}
	m.dropWith(t.drop, t.result)
}

// dropWith runs a function drop_fn gave.
func (m *machine) dropWith(fn value, c *cell) {
	if f, ok := fn.(closure); ok && f.dropOf != nil {
		m.drop(f.dropOf, c, "value dropped by the runtime")
	}
}

func handle(x any) pointer {
	return pointer{cells: []*cell{{x}}, life: &life{what: "runtime object"}}
}

func object[T any](m *machine, v value) T {
	p, ok := v.(pointer)
	if ok && !p.null() {
		if x, ok := m.deref(p).v.(T); ok {
			return x
		}
	}
	m.fail("runtime call on a dead or missing handle, in %s", m.where())
	panic("unreachable")
}

func (m *machine) callStmt(fr *frame, s *mir.Call) {
	var f *mir.Func
	var env value
	if s.Sym != "" {
		f = m.fn(s.Sym)
	} else {
		v := m.place(fr, s.Ptr.Place).v
		if s.Ptr.Kind == mir.OpConst {
			m.unsupported("call of a constant")
		}
		if p, ok := v.(pointer); ok {
			v = m.deref(p).v
		}
		c, ok := v.(closure)
		if !ok || c.sym == "" {
			m.fail("call of a func value that is gone: %s", m.name(fr, s.Ptr.Place))
		}
		f, env = m.fn(c.sym), c.env
	}
	args := make([]value, len(s.Args))
	for i, o := range s.Args {
		if !isVoid(o.Type) {
			args[i] = m.operand(fr, o)
		}
	}
	if s.Sym == "" && f.NParams > len(args) {
		args = append(args, env)
	}
	// What is handed over by value leaves the caller with nothing to drop.
	ret := m.call(f, args)
	if t := fr.f.PlaceType(s.Dst); !isVoid(t) {
		if ret.v == nil {
			m.fail("%s returned no value", f.Sym)
		}
		m.set(fr, s.Dst, ret.v)
	}
}

// extern is a call of a C function of the runtime.
func (m *machine) extern(f *mir.Func, a []value) value {
	s := &m.sched
	num := func(i int) int64 { n, _ := a[i].(int64); return n }
	bytes := func(p value, n int64) []byte {
		b := make([]byte, n)
		for i := range n {
			q, ok := p.(pointer)
			if !ok {
				m.unsupported("bytes from %T", p)
			}
			v, ok := m.elem(q, i).v.(int64)
			if !ok {
				m.fail("%s reads a byte with no value", f.Sym)
			}
			b[i] = byte(v)
		}
		return b
	}
	store := func(p value, v value) {
		q, ok := p.(pointer)
		if !ok {
			m.unsupported("out argument %T", p)
		}
		m.deref(q).v = v
	}
	switch f.Sym {
	case "rt_out_write":
		if m.out.Len()+int(num(1)) > 1<<22 {
			m.unsupported("too much output")
		}
		m.out.Write(bytes(a[0], num(1)))
		return nil
	case "rt_write":
		if num(0) == 1 {
			m.out.Write(bytes(a[1], num(2)))
		}
		return num(2)
	case "rt_out_flush", "rt_yield":
		m.block(nil)
		return nil
	case "rt_sleep_ns":
		m.unsupported("sleeping")
	case "rt_exit":
		panic(exit{int(num(0))})
	case "rt_num_cpus":
		return int64(4)
	case "rt_isatty":
		return int64(0)
	case "rt_cancelled":
		return int64(0)
	case "rt_crc32":
		return int64(-1) // no instructions: the library's tables do it
	case "rt_argc":
		return int64(1)
	case "memcmp":
		return int64(bytes0.Compare(bytes(a[0], num(2)), bytes(a[1], num(2))))
	case "memchr":
		at := bytes0.IndexByte(bytes(a[0], num(2)), byte(num(1)))
		if at < 0 {
			return pointer{}
		}
		p := a[0].(pointer)
		p.i += at
		return p
	case "memrchr":
		at := bytes0.LastIndexByte(bytes(a[0], num(2)), byte(num(1)))
		if at < 0 {
			return pointer{}
		}
		p := a[0].(pointer)
		p.i += at
		return p
	case "rt_fmt_float":
		x := a[0].(float64)
		verb := byte(num(1))
		text := strconv.FormatFloat(x, verb, int(int32(num(2))), int(num(3)))
		for i := range len(text) {
			p := a[4].(pointer)
			m.elem(p, int64(i)).v = int64(text[i])
		}
		return int64(len(text))
	case "rt_parse_float":
		x, err := strconv.ParseFloat(string(bytes(a[0], num(1))), 64)
		store(a[2], x)
		return b2i(err == nil)
	case "rt_closure_enter":
		c := m.deref(a[0].(pointer))
		if c.v == int64(1) {
			m.die("closure that changes its captures called while it runs")
		}
		c.v = int64(1)
		return nil
	case "rt_closure_idle":
		return b2i(m.deref(a[0].(pointer)).v == int64(0))
	case "rt_closure_leave":
		m.deref(a[0].(pointer)).v = int64(0)
		return nil

	case "rt_scope_init":
		s.scopes[m.scopeCell(a[0])] = &scope{}
		if s.coro != nil {
			s.coro.scopes++
		}
		return nil
	case "rt_scope_join":
		sc := s.scopes[m.scopeCell(a[0])]
		if sc == nil {
			m.fail("join of a scope that was never set up")
		}
		m.block(func() bool {
			for _, t := range sc.tasks {
				if !t.done {
					return false
				}
			}
			return true
		})
		if s.coro != nil {
			s.coro.scopes--
		}
		return nil
	case "rt_scope_cancel":
		m.unsupported("cancellation")
	case "rt_task_new":
		sc := s.scopes[m.scopeCell(a[0])]
		if sc == nil {
			m.fail("go outside a scope that is set up")
		}
		fn, ok := a[1].(closure)
		if !ok {
			m.unsupported("task entry %T", a[1])
		}
		t := &spawned{fn: fn.sym, env: &cell{}, result: &cell{}, drop: a[4], scope: sc}
		sc.tasks = append(sc.tasks, t)
		return handle(t)
	case "rt_task_env":
		t := object[*spawned](m, a[0])
		return pointer{cells: []*cell{t.env}, life: &life{what: "task arguments"}}
	case "rt_task_start":
		m.start(object[*spawned](m, a[0]))
		return nil
	case "rt_task_wait":
		t := object[*spawned](m, a[0])
		if t.waited {
			m.die("task waited for twice")
		}
		m.block(func() bool { return t.done })
		t.waited = true
		return pointer{cells: []*cell{t.result}, life: &life{what: "task result"}}
	case "rt_task_release":
		t := object[*spawned](m, a[0])
		if t.released {
			m.fail("task handle released twice")
		}
		t.released = true
		if t.done {
			m.dropResult(t)
		}
		return nil

	case "rt_chan_new":
		return handle(&channel{cap: num(1), refs: 1, drop: a[2]})
	case "rt_chan_retain":
		object[*channel](m, a[0]).refs++
		return nil
	case "rt_chan_release":
		c := object[*channel](m, a[0])
		if c.refs--; c.refs < 0 {
			m.fail("channel released too often")
		}
		if c.refs == 0 {
			for _, v := range c.q {
				m.dropWith(c.drop, &cell{v})
			}
			c.q = nil
		}
		return nil
	case "rt_chan_close":
		c := object[*channel](m, a[0])
		if c.closed {
			m.die("close of closed channel")
		}
		c.closed = true
		return nil
	case "rt_chan_len":
		return int64(len(object[*channel](m, a[0]).q))
	case "rt_chan_send":
		c := object[*channel](m, a[0])
		m.block(func() bool { return c.closed || int64(len(c.q)) < max(c.cap, 1) })
		if c.closed {
			m.die("send on closed channel")
		}
		src := m.deref(a[1].(pointer))
		if src.v == nil {
			m.fail("send of a value that is gone")
		}
		// The sender forgets its own copy.
		c.q = append(c.q, clone(src.v))
		if c.cap == 0 {
			n := c.received + len(c.q)
			m.block(func() bool { return c.received >= n })
		}
		return int64(1)
	case "rt_chan_recv":
		c := object[*channel](m, a[0])
		m.block(func() bool { return c.closed || len(c.q) > 0 })
		if len(c.q) == 0 {
			return int64(0)
		}
		store(a[1], c.q[0])
		c.q = c.q[1:]
		c.received++
		return int64(1)

	case "rt_mutex_lock":
		c := m.deref(a[0].(pointer))
		m.block(func() bool { return s.locks[c] == 0 })
		s.locks[c] = -1
		return nil
	case "rt_rw_lock":
		c := m.deref(a[0].(pointer))
		if num(1) != 0 {
			m.block(func() bool { return s.locks[c] == 0 })
			s.locks[c] = -1
			return nil
		}
		m.block(func() bool { return s.locks[c] >= 0 })
		s.locks[c]++
		return nil
	case "rt_rw_unlock":
		c := m.deref(a[0].(pointer))
		switch n := s.locks[c]; {
		case num(1) != 0 && n == -1:
			s.locks[c] = 0
		case num(1) == 0 && n > 0:
			s.locks[c]--
		default:
			m.fail("unlock of a lock that isn't held")
		}
		return nil
	case "rt_held_enter", "rt_held_leave": // no panic is contained in here
		return nil
	case "rt_rw_poisoned":
		return int64(0)
	case "rt_mutex_unlock":
		delete(s.locks, m.deref(a[0].(pointer)))
		return nil

	case "rt_coro_new":
		fn, ok := a[0].(closure)
		if !ok {
			m.unsupported("coroutine entry %T", a[0])
		}
		return handle(&coroutine{fn: fn.sym, arg: a[1], in: make(chan bool), out: make(chan bool)})
	case "rt_coro_resume":
		co := object[*coroutine](m, a[0])
		if co.inside {
			m.die("generator resumed while running")
		}
		return b2i(m.resume(co))
	case "rt_coro_yield":
		co := object[*coroutine](m, a[0])
		if co.scopes > 0 {
			m.die("yield while a task scope is open")
		}
		s.current.wake = co.out
		co.inside = false
		co.out <- true
		<-co.in
		co.inside = true
		s.current.wake = co.in
		return nil
	case "rt_coro_suspended":
		co := object[*coroutine](m, a[0])
		return b2i(co.started && !co.finished && !co.inside)
	case "rt_coro_free":
		p := a[0].(pointer)
		m.deref(p)
		p.life.dead = true
		return nil
	}
	m.unsupported("extern %s", f.Sym)
	return nil
}

func (m *machine) scopeCell(v value) *cell {
	p, ok := v.(pointer)
	if !ok {
		m.unsupported("scope %T", v)
	}
	return m.deref(p)
}

// resume runs a coroutine to its next yield. It reports false when the body has
// returned.
func (m *machine) resume(co *coroutine) bool {
	if co.finished {
		return false
	}
	s := &m.sched
	t := s.current
	back := t.wake
	t.wake = co.in
	co.inside = true
	if !co.started {
		co.started = true
		go func() {
			<-co.in
			err := m.guard(func() { m.call(m.fn(co.fn), []value{co.arg}) })
			if err != nil {
				s.err = err
			}
			co.finished, co.inside = true, false
			co.out <- true
		}()
	}
	depth, trace := m.depth, len(m.trace)
	outer := s.coro
	s.coro = co
	co.in <- true
	<-co.out
	s.coro = outer
	m.depth, m.trace = depth, m.trace[:min(trace, len(m.trace))]
	t.wake = back
	if s.err != nil {
		m.rethrow()
	}
	if s.exit != nil {
		panic(*s.exit)
	}
	return !co.finished
}
