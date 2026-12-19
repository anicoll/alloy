package model

import (
	"fmt"
	"sort"
	"strings"
)

// ident is one name bound in a frame environment: a data object, a
// WaitGroup, or a channel. Sync identities are shared across frames
// (passing wg or ch as an argument binds the same identity), so a
// WaitGroup or channel operation through any alias denotes the same
// group or channel.
type ident struct {
	kind  string // "object", "group" or "channel"
	obj   *Object
	group *Group
	ch    *Channel
}

// fstack is one frame: the function it runs, its program counter, its
// environment, and the name in the parent frame where this frame's
// returned object is bound (empty for the entry frame).
type fstack struct {
	Fn           *Func
	PC           int
	Env          map[string]*ident
	ResultTarget string // parent-frame name bound to this frame's result
}

// goroutine is one thread of control: a call stack and a Done flag.
type goroutine struct {
	ID    int
	Stack []*fstack
	Done  bool
}

func (g *goroutine) cur() *fstack {
	if len(g.Stack) == 0 {
		return nil
	}
	return g.Stack[len(g.Stack)-1]
}

func (g *goroutine) push(fn *Func) {
	g.Stack = append(g.Stack, &fstack{Fn: fn, Env: map[string]*ident{}})
}

func (g *goroutine) pop() {
	g.Stack = g.Stack[:len(g.Stack)-1]
	if len(g.Stack) == 0 {
		g.Done = true
	}
}

// world is the model's fixed point: object, group and channel
// identities, and the goroutine table. Group and channel identities are
// keyed by their declared name, so an identity passed as an argument
// denotes the same group or channel.
type world struct {
	prog   *Program
	objs   map[int]*Object
	groups map[string]*Group
	chans  map[string]*Channel
	gs     map[int]*goroutine
	nextID int
	gen    int
}

func newWorld(prog *Program) *world {
	w := &world{
		prog:   prog,
		objs:   map[int]*Object{},
		groups: map[string]*Group{},
		chans:  map[string]*Channel{},
		gs:     map[int]*goroutine{},
		nextID: 1,
	}
	for _, gd := range prog.Groups {
		w.groups[gd.Name] = &Group{ID: len(w.groups) + 1, Name: gd.Name, Counter: gd.Counter}
	}
	for _, cd := range prog.Channels {
		w.chans[cd.Name] = &Channel{ID: len(w.chans) + 1, Name: cd.Name, Buf: nil, Cap: cd.Cap}
	}
	// Only the entry function "main" gets an initial goroutine; every
	// other function runs as the callee of a CALL or SPAWN, which binds
	// its parameters to the argument identities.
	for i := range prog.Functions {
		fn := &prog.Functions[i]
		if fn.Name != "main" {
			continue
		}
		g := &goroutine{ID: w.nextID}
		w.nextID++
		w.gs[g.ID] = g
		g.push(fn)
	}
	return w
}

func (w *world) chanDecl(name string) (*Channel, bool) {
	c, ok := w.chans[name]
	return c, ok
}

func (w *world) groupDecl(name string) (*Group, bool) {
	g, ok := w.groups[name]
	return g, ok
}

func (w *world) chanList() []*Channel {
	l := make([]*Channel, 0, len(w.chans))
	for _, c := range w.chans {
		l = append(l, c)
	}
	sort.Slice(l, func(i, j int) bool { return l[i].Name < l[j].Name })
	return l
}

func (w *world) groupList() []*Group {
	l := make([]*Group, 0, len(w.groups))
	for _, g := range w.groups {
		l = append(l, g)
	}
	sort.Slice(l, func(i, j int) bool { return l[i].Name < l[j].Name })
	return l
}

func (w *world) fun(name string) (*Func, bool) {
	for i := range w.prog.Functions {
		fn := &w.prog.Functions[i]
		if fn.Name == name {
			return fn, true
		}
	}
	return nil, false
}

func (w *world) nextGen() int {
	w.gen++
	return w.gen
}

// snap is a deep copy of the mutable world, so the scheduler can
// snapshot before each branch and restore after: the exploration is a
// faithful state-space walk rather than a single trajectory.
type snap struct {
	objs   map[int]*Object
	groups map[string]*Group
	chans  map[string]*Channel
	gs     map[int]*goroutine
}

func (w *world) snapshot() snap {
	s := snap{
		objs:   map[int]*Object{},
		groups: map[string]*Group{},
		chans:  map[string]*Channel{},
		gs:     map[int]*goroutine{},
	}
	for id, o := range w.objs {
		if o == nil {
			continue
		}
		c := *o
		s.objs[id] = &c
	}
	for name, g := range w.groups {
		c := *g
		s.groups[name] = &c
	}
	for name, c := range w.chans {
		c2 := *c
		c2.Buf = append([]*Object{}, c.Buf...)
		s.chans[name] = &c2
	}
	for id, g := range w.gs {
		cg := &goroutine{ID: g.ID, Done: g.Done}
		for _, f := range g.Stack {
			fe := map[string]*ident{}
			for n, b := range f.Env {
				fe[n] = b
			}
			cg.Stack = append(cg.Stack, &fstack{Fn: f.Fn, PC: f.PC, Env: fe, ResultTarget: f.ResultTarget})
		}
		s.gs[id] = cg
	}
	return s
}

func (w *world) restore(s snap) {
	w.objs = s.objs
	w.groups = s.groups
	w.chans = s.chans
	w.gs = s.gs
}

// machine runs programs over a world, exploring the scheduler's
// choice space under explicit bounds.
type machine struct {
	prog  *Program
	world *world
	opts  Options

	order []int // goroutine ID order

	steps int
	trace []string
	seen  map[string]bool
	viol  []Violation
	cyc   bool
	trunc bool
	// branchChoice selects the successor of an OpBranch while
	// stepping it during exploration (-1/0: Target, 1: TargetFalse).
	branchChoice int
}

func run(prog *Program, o Options) *Verdict {
	o = o.withDefaults()
	m := &machine{prog: prog, opts: o}
	m.world = newWorld(prog)
	m.seen = map[string]bool{}
	var ws []*goroutine
	for _, g := range m.world.gs {
		ws = append(ws, g)
	}
	sort.Slice(ws, func(i, j int) bool { return ws[i].ID < ws[j].ID })
	for _, g := range ws {
		m.order = append(m.order, g.ID)
	}
	m.trace = append(m.trace, "MAIN: enters main")
	if len(m.world.gs) == 0 {
		return &Verdict{
			Sound:       len(m.prog.Unsupported) == 0,
			Unsupported: m.prog.Unsupported,
			Bounds:      m.bounds(),
		}
	}
	m.explore()
	m.checkTermination()
	v := &Verdict{
		Sound:       len(m.viol) == 0 && len(m.prog.Unsupported) == 0,
		Errors:      m.viol,
		Unsupported: m.prog.Unsupported,
		Bounds:      m.bounds(),
		Complete:    !m.cyc && !m.trunc,
	}
	return v
}

func (m *machine) bounds() Bounds {
	return Bounds{
		MaxGoroutines:   m.opts.MaxGoroutines,
		MaxChannelDepth: int(m.opts.MaxChannelDepth),
		MaxSteps:        m.opts.MaxSteps,
		MaxAlloc:        m.opts.MaxAlloc,
		StepsTaken:      m.steps,
		Schedules:       len(m.seen),
	}
}

// explore walks the reachable state space: at each state it tries every
// runnable goroutine in ID order, stepping one instruction per branch.
// Visited states are memoized, so the exploration is finite even when
// the program admits unbounded schedules.
func (m *machine) explore() {
	h := m.hash()
	if m.seen[h] {
		return
	}
	m.seen[h] = true
	if m.steps >= m.opts.MaxSteps {
		m.trunc = true
		return
	}
	// If all goroutines have terminated, check for outstanding obligations
	// (values left in channel buffers, WaitGroup counters that were never zeroed).
	if m.allTerminated() {
		m.checkTermination()
		return
	}
	// Dynamically collect all live goroutines (including ones spawned during
	// exploration) and try stepping each one that is not blocked.
	ids := make([]int, 0, len(m.world.gs))
	for id := range m.world.gs {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		g := m.world.gs[id]
		if g == nil || m.blocked(g) {
			continue
		}
		// A conditional branch inside one goroutine is also a choice
		// point: explore both successors as distinct schedules.
		if f := g.cur(); f != nil && f.PC >= 0 && f.PC < len(f.Fn.Instrs) && f.Fn.Instrs[f.PC].Op == OpBranch {
			for _, choice := range []int{0, 1} {
				s := m.world.snapshot()
				m.branchChoice = choice
				m.step(g)
				m.branchChoice = 0
				m.explore()
				m.world.restore(s)
				if m.trunc {
					return
				}
			}
			continue
		}
		s := m.world.snapshot()
		m.step(g)
		m.explore()
		m.world.restore(s)
		if m.trunc {
			return
		}
	}
}

// allTerminated reports whether every goroutine in the world has terminated
// (i.e., has an empty stack).
func (m *machine) allTerminated() bool {
	if len(m.world.gs) == 0 {
		return true
	}
	for _, g := range m.world.gs {
		if g == nil || len(g.Stack) > 0 {
			return false
		}
	}
	return true
}

func (m *machine) blocked(g *goroutine) bool {
	f := g.cur()
	if f == nil {
		return true
	}
	if f.PC >= len(f.Fn.Instrs) {
		return false
	}
	in := f.Fn.Instrs[f.PC]
	switch in.Op {
	case OpSend:
		c, ok := m.world.chanDecl(in.Chan)
		return ok && len(c.Buf) >= c.Cap
	case OpReceive:
		c, ok := m.world.chanDecl(in.Chan)
		return ok && len(c.Buf) == 0
	case OpWait:
		g, ok := m.world.groupDecl(in.Ptr)
		return ok && g.Counter > 0
	}
	return false
}

// step advances the leading goroutine by one instruction.
func (m *machine) step(g *goroutine) {
	f := g.cur()
	if f == nil || f.PC >= len(f.Fn.Instrs) {
		m.doReturn(g, Instr{})
		return
	}
	in := f.Fn.Instrs[f.PC]
	f.PC++
	m.steps++
	m.trace = append(m.trace, fmt.Sprintf("G%d: %s", g.ID, m.render(in)))
	m.apply(g, in)
	// Jump/Return are epsilon transitions: no other goroutine can be
	// scheduled between a modelled operation and the control transfer
	// (or frame exit) that immediately follows it. This keeps a
	// Done followed by block-exit jumps/return atomic with the frame
	// discharge, matching end-of-body return below.
	for guard := 0; guard < 10000; guard++ {
		f2 := g.cur()
		if f2 == nil || f2.PC < 0 || f2.PC >= len(f2.Fn.Instrs) {
			break
		}
		nxt := f2.Fn.Instrs[f2.PC]
		if nxt.Op != OpJump && nxt.Op != OpReturn {
			break
		}
		f2.PC++
		m.apply(g, nxt)
	}
	// Reaching the end of a function body returns within the same step:
	// no other instruction can be scheduled between the last modelled
	// operation and the frame going out of scope, so a completion signal
	// that is the last instruction discharges the frame before another
	// goroutine can observe it.
	if g.cur() == f && f.PC >= len(f.Fn.Instrs) {
		m.doReturn(g, Instr{})
	}
}

func (m *machine) render(in Instr) string {
	switch in.Op {
	case OpAlloc:
		return fmt.Sprintf("%s := %s(%s)", in.Name, in.Callee, strings.Join(in.Args, ", "))
	case OpAlias:
		return fmt.Sprintf("%s = %s", in.Name, in.Ptr)
	case OpMove:
		return fmt.Sprintf("move %s -> %s", in.Ptr, in.Name)
	case OpRead:
		return fmt.Sprintf("r := %s", in.Ptr)
	case OpWrite:
		return fmt.Sprintf("%s = w", in.Ptr)
	case OpBorrow:
		return fmt.Sprintf("borrow %s", in.Ptr)
	case OpSpawn:
		return fmt.Sprintf("go %s(%s)", in.Callee, strings.Join(in.Args, ", "))
	case OpSend:
		return fmt.Sprintf("%s <- %s", in.Chan, in.Ptr)
	case OpReceive:
		return fmt.Sprintf("%s = <-%s", in.Name, in.Chan)
	case OpSignal:
		return fmt.Sprintf("%s.Done()", in.Ptr)
	case OpWait:
		return fmt.Sprintf("%s.Wait()", in.Ptr)
	case OpRelease:
		return fmt.Sprintf("release %s", in.Ptr)
	case OpReturn:
		return "return"
	case OpPanic:
		return "panic"
	case OpAdd:
		return fmt.Sprintf("%s.Add(%d)", in.Ptr, in.Param)
	case OpCall:
		return fmt.Sprintf("%s := %s(%s)", in.Name, in.Callee, strings.Join(in.Args, ", "))
	case OpJump:
		return fmt.Sprintf("jump -> %d", in.Target)
	case OpBranch:
		return fmt.Sprintf("branch -> %d / %d", in.Target, in.TargetFalse)
	}
	return in.Op.String()
}

func (m *machine) apply(g *goroutine, in Instr) {
	switch in.Op {
	case OpAlloc:
		m.doAlloc(g, in)
	case OpAlias:
		m.doAlias(g, in)
	case OpMove:
		m.doMove(g, in)
	case OpBorrow:
		m.doBorrow(g, in)
	case OpRead:
		m.doAccess(g, in, "read")
	case OpWrite:
		m.doAccess(g, in, "write")
	case OpSpawn:
		m.doSpawn(g, in)
	case OpSend:
		m.doSend(g, in)
	case OpReceive:
		m.doReceive(g, in)
	case OpSignal:
		m.doSignal(g, in)
	case OpWait:
		// blocked() keeps the frame off the runnable set while the
		// counter is positive; stepping here would admit the join.
	case OpRelease:
		m.doRelease(g, in)
	case OpReturn:
		m.doReturn(g, in)
	case OpPanic:
		m.doPanic(g, in)
	case OpAdd:
		m.doAdd(g, in)
	case OpCall:
		m.doCall(g, in)
	case OpJump:
		if f := g.cur(); f != nil {
			f.PC = in.Target
		}
	case OpBranch:
		if f := g.cur(); f != nil {
			if m.branchChoice == 1 {
				f.PC = in.TargetFalse
			} else {
				f.PC = in.Target
			}
		}
	}
}

// checkTermination reports obligations that were never discharged when
// every goroutine has terminated: values left in channel buffers and
// WaitGroup counters that were never zeroed.
func (m *machine) checkTermination() {
	for _, c := range m.world.chanList() {
		if len(c.Buf) > 0 {
			m.record("outstanding_obligation",
				fmt.Sprintf("channel %s holds %d unreceived value(s) at termination", c.Name, len(c.Buf)),
				c.Name)
		}
	}
	for _, g := range m.world.groupList() {
		if g.Counter > 0 {
			m.record("outstanding_obligation",
				fmt.Sprintf("WaitGroup %s holds an unfinished obligation at termination", g.Name),
				g.Name)
		}
	}
}
