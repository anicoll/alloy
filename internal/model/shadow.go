package model

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// ShadowEvent is one dynamically observed allocation, access or
// logical release in a shadow run. Physical deallocation never
// happens: a release only marks the tracked identity dead.
type ShadowEvent struct {
	Seq        int    `json:"seq"`
	Goroutine  int    `json:"goroutine"`
	Kind       string `json:"kind"` // alloc, access, access_after_release, release, duplicate_release
	ObjectID   int    `json:"object_id"`
	Generation int    `json:"generation"`
	State      string `json:"state,omitempty"`
	Pos        string `json:"pos,omitempty"`
	Detail     string `json:"detail,omitempty"`
}

// ShadowViolation is a lifetime violation observed by a shadow run,
// with the allocation/release/access positions that explain it.
type ShadowViolation struct {
	Code          string   `json:"code"`
	Message       string   `json:"message"`
	Object        string   `json:"object"`
	AllocationPos string   `json:"allocation_pos,omitempty"`
	ReleasePos    string   `json:"release_pos,omitempty"`
	AccessPos     string   `json:"access_pos,omitempty"`
	Hint          string   `json:"hint,omitempty"`
	Trace         []string `json:"trace,omitempty"`
}

// ShadowReport is the result of executing the modelled program in
// shadow mode: stock Go memory management is retained physically,
// while proposed release points are applied only to tracked logical
// identities so later accesses and duplicate releases are detected.
type ShadowReport struct {
	Sound       bool              `json:"sound"`
	Complete    bool              `json:"complete"`
	Steps       int               `json:"steps"`
	Events      []ShadowEvent     `json:"events,omitempty"`
	Violations  []ShadowViolation `json:"violations,omitempty"`
	Unsupported []string          `json:"unsupported,omitempty"`
	Gaps        []string          `json:"gaps,omitempty"`
	Bounds      Bounds            `json:"bounds"`
}

// ShadowRun executes prog deterministically in shadow mode: at each
// step the lowest-numbered runnable goroutine advances. Unlike Verify
// it does not enumerate interleavings; it records dynamic identities
// and logical-release events for the executed schedule. Unsupported
// shapes and blocked/truncated execution are reported as gaps and
// fail closed (Sound=false).
func ShadowRun(prog *Program, o Options) *ShadowReport {
	o = o.withDefaults()
	rep := &ShadowReport{
		Events:      []ShadowEvent{},
		Violations:  []ShadowViolation{},
		Unsupported: append([]string{}, prog.Unsupported...),
	}
	for _, fn := range prog.Functions {
		for _, in := range fn.Instrs {
			if in.Op == OpBranch {
				rep.Gaps = append(rep.Gaps, "branched control flow: shadow follows the true successor only (model verification explores both)")
				goto branched
			}
		}
	}
branched:
	m := &machine{prog: prog, opts: o, seen: map[string]bool{}}
	m.world = newWorld(prog)
	for _, g := range m.world.gs {
		m.order = append(m.order, g.ID)
	}
	sort.Ints(m.order)
	m.trace = append(m.trace, "MAIN: enters main")
	rep.Bounds = m.bounds()
	if len(m.world.gs) == 0 {
		rep.Gaps = append(rep.Gaps, "no modelled entry goroutine (no main function)")
		rep.Sound = false
		return rep
	}

	seq := 0
	emit := func(ev ShadowEvent) {
		seq++
		ev.Seq = seq
		rep.Events = append(rep.Events, ev)
	}

	for {
		if m.allTerminated() {
			rep.Complete = true
			break
		}
		if m.steps >= o.MaxSteps {
			rep.Gaps = append(rep.Gaps, fmt.Sprintf("shadow execution truncated at %d steps", o.MaxSteps))
			break
		}
		g := runnableGoroutine(m)
		if g == nil {
			rep.Gaps = append(rep.Gaps, "shadow execution blocked: no runnable goroutine")
			break
		}
		before := map[int]bool{}
		for id := range m.world.objs {
			before[id] = true
		}
		f := g.cur()
		var in Instr
		if f != nil && f.PC < len(f.Fn.Instrs) {
			in = f.Fn.Instrs[f.PC]
		}
		var obj *Object
		objState := ""
		if in.Ptr != "" {
			if id := m.resolve(g, in.Ptr); id != nil && id.kind == "object" {
				obj = id.obj
				objState = obj.State.String()
			}
		}
		m.step(g)
		if m.abandon {
			rep.Gaps = append(rep.Gaps, fmt.Sprintf("shadow execution cut by bound: %s", strings.Join(m.truncated(), ", ")))
			break
		}

		switch {
		case in.Op == OpAlloc:
			for id, o2 := range m.world.objs {
				if o2 != nil && !before[id] {
					emit(ShadowEvent{Goroutine: g.ID, Kind: "alloc", ObjectID: o2.ID, Generation: o2.Generation, State: o2.State.String(), Pos: in.Pos, Detail: in.Name})
				}
			}
		case in.Op == OpRead || in.Op == OpWrite:
			if obj != nil {
				kind := "access"
				if objState == StateReleased.String() {
					kind = "access_after_release"
				}
				emit(ShadowEvent{Goroutine: g.ID, Kind: kind, ObjectID: obj.ID, Generation: obj.Generation, State: objState, Pos: in.Pos, Detail: in.Ptr + " " + in.Op.String()})
			}
		case in.Op == OpRelease:
			if obj != nil {
				kind := "release"
				if objState == StateReleased.String() {
					kind = "duplicate_release"
				}
				emit(ShadowEvent{Goroutine: g.ID, Kind: kind, ObjectID: obj.ID, Generation: obj.Generation, State: obj.State.String(), Pos: in.Pos, Detail: in.Ptr})
			}
		}
	}
	if rep.Complete {
		m.checkTermination()
	}
	rep.Steps = m.steps
	rep.Bounds = m.bounds()
	rep.Bounds.StepsTaken = m.steps

	for _, v := range m.viol {
		sv := ShadowViolation{Code: v.Code, Message: v.Msg, Object: v.Obj, Hint: v.Hint, Trace: v.Trace}
		if id, err := strconv.Atoi(strings.TrimPrefix(v.Obj, "#")); err == nil {
			for _, ev := range rep.Events {
				if ev.ObjectID != id {
					continue
				}
				switch ev.Kind {
				case "alloc":
					if sv.AllocationPos == "" {
						sv.AllocationPos = ev.Pos
					}
				case "release", "duplicate_release":
					if sv.ReleasePos == "" {
						sv.ReleasePos = ev.Pos
					}
				case "access", "access_after_release":
					sv.AccessPos = ev.Pos // last observed access explains the report
				}
			}
		}
		rep.Violations = append(rep.Violations, sv)
	}
	rep.Sound = len(rep.Violations) == 0 && len(rep.Unsupported) == 0 && len(rep.Gaps) == 0
	return rep
}

func runnableGoroutine(m *machine) *goroutine {
	ids := make([]int, 0, len(m.world.gs))
	for id := range m.world.gs {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	for _, id := range ids {
		g := m.world.gs[id]
		if g == nil || g.Done || m.blocked(g) {
			continue
		}
		if g.cur() != nil {
			return g
		}
	}
	return nil
}
