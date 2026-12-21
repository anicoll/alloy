// Package model is the independent bounded ownership model checker (§2 of
// the verification review). It shares no evidence with the inference
// engine (internal/flow, internal/check): it builds its own program
// model from SSA, enumerates bounded goroutine interleavings, and checks
// the safety invariants against every admitted schedule.
//
// The model is deliberately simple and conservative: anything it cannot
// model is reported as an unsupported operation and the affected site
// fails closed. Bounded verification is not a general proof of
// soundness; the verdict always states its bounds and coverage.
package model

import "fmt"

// Op is one modelled ownership operation.
type Op int

const (
	OpAlloc   Op = iota // object created (make/new); binds a name to a fresh identity
	OpAlias             // a second name bound to an existing identity (assignment)
	OpBorrow            // a pointer handed to another function or goroutine
	OpRead              // load through a name
	OpWrite             // store through a name
	OpMove              // ownership transferred by assignment: the source name is dropped
	OpSpawn             // go statement: a new goroutine starts at the callee's entry
	OpSend              // channel send: the tracked value leaves this goroutine
	OpReceive           // channel receive: the tracked value enters this goroutine
	OpSignal            // completion signal (wg.Done)
	OpWait              // join (wg.Wait)
	OpRelease           // the proposed reclamation point: the object is freed here
	OpReturn            // function return: bindings go out of scope
	OpPanic             // exceptional termination (deferred and panic paths)
	OpAdd               // arm a WaitGroup counter (wg.Add): an obligation is created
	OpCall              // direct call: enter the callee on the current goroutine
	OpJump              // unconditional intra-function jump to Target instruction index
	OpBranch            // conditional intra-function branch: Target (true) or TargetFalse (false); the scheduler explores both
)

// String renders the op for diagnostics.
func (o Op) String() string {
	switch o {
	case OpAlloc:
		return "ALLOC"
	case OpAlias:
		return "ALIAS"
	case OpBorrow:
		return "BORROW"
	case OpRead:
		return "READ"
	case OpWrite:
		return "WRITE"
	case OpMove:
		return "MOVE"
	case OpSpawn:
		return "SPAWN"
	case OpSend:
		return "SEND"
	case OpReceive:
		return "RECEIVE"
	case OpSignal:
		return "SIGNAL"
	case OpWait:
		return "WAIT"
	case OpRelease:
		return "RELEASE"
	case OpReturn:
		return "RETURN"
	case OpPanic:
		return "PANIC"
	case OpAdd:
		return "ADD"
	case OpCall:
		return "CALL"
	case OpJump:
		return "JUMP"
	case OpBranch:
		return "BRANCH"
	}
	return "UNKNOWN_OP"
}

// State is an object's lifecycle state.
type State int

const (
	StateLive     State = iota // allocated, not yet released
	StateReleased              // freed at a release point
)

// String renders the state for diagnostics.
func (s State) String() string {
	if s == StateReleased {
		return "released"
	}
	return "live"
}

// Group is a WaitGroup identity: a name and a counter. A SIGNAL
// decrements; a WAIT blocks while the counter is positive.
type Group struct {
	ID      int
	Name    string
	Counter int
}

// Channel is a channel identity: a name, a bounded queue of object
// references and a capacity.
type Channel struct {
	ID   int
	Name string
	Buf  []*Object
	Cap  int
}

// Object is one dynamic allocation tracked by the model: an identity
// (ID), the generation of the goroutine that created it, its lifecycle
// state, the goroutine that currently owns it, how many alias names are
// bound to the identity, and how many borrows are outstanding.
type Object struct {
	ID         int   // allocation identity, unique per dynamic allocation
	Generation int   // creating goroutine generation; reused addresses must not validate stale IDs
	State      State // live or released
	Owner      int   // goroutine ID currently holding ownership (-1: no owner)
	Aliases    int   // number of alias names bound to the identity
	Borrows    int   // outstanding borrow count (BORROW without matching discharge)
}

// NameRef renders the object identity for diagnostics ("#17").
func (o *Object) NameRef() string {
	if o == nil {
		return "<nil>"
	}
	return fmt.Sprintf("#%d", o.ID)
}

// Instr is one modelled ownership operation with its operands.
type Instr struct {
	Op          Op
	Pos         string   // source position, rendered for diagnostics
	Ptr         string   // operand name: the value being accessed, signalled or released
	Name        string   // binding target name (Alloc/Alias/Move/Receive)
	Chan        string   // channel identity name (Send/Receive)
	Param       int      // channel capacity at creation (Alloc of a channel)
	Callee      string   // callee function name (Spawn), resolved by the frontend
	Args        []string // positional argument names (Spawn)
	Target      int      // true-branch / jump target instruction index (Jump/Branch)
	TargetFalse int      // false-branch target instruction index (Branch)
	// Plan marks an OpRelease inserted at an analyser-proposed release
	// point (frontend.TranslateWithPlans), as opposed to the model's own
	// scope-end proposal. A plan release is checked temporally: no access
	// or second release may follow it. Alias/borrow exclusivity is not
	// re-checked for plan releases: a transferred ownership still shows
	// parent-frame bindings until that frame returns, and exclusivity is
	// the transfer proof's obligation, not a timing fact the scheduler
	// can refute.
	Plan bool
}

// PlanRelease is one analyser-proposed release point: release the
// allocation after the instruction at AfterPos in Function. Function is
// the SSA rendering (e.g. "example.com/pkg.launch$1"); AfterPos is an
// absolute source position.
type PlanRelease struct {
	Function string
	AfterPos string
	Kind     string
}

// ReleasePlan is the analyser's proposed reclamation for one static
// allocation site, keyed by the site's absolute position.
type ReleasePlan struct {
	AllocationPos string
	Releases      []PlanRelease
}

// PlanOutcome reports whether one ReleasePlan was applied to the
// modelled program. A plan that cannot be mapped onto a unique modelled
// allocation and unique release anchors is not applied: the model's own
// scope-end proposal remains, and the site fails closed.
type PlanOutcome struct {
	AllocationPos string
	Applied       bool
	Reason        string
}

// Func is one function entry in the program: a flat instruction
// sequence. Functions whose SSA shape is not straight-line (branches,
// defers, loops) are rejected by the frontend as unsupported.
type Func struct {
	Name   string
	Params []string
	Instrs []Instr
	Pos    string
}

// ChanDecl declares a channel identity: a name and a buffer capacity.
// Channel identities are program-level: a channel passed as an argument
// denotes the same identity, so the frontend resolves parameter names to
// the declared name before emitting Send/Receive.
type ChanDecl struct {
	Name string
	Cap  int
}

// GroupDecl declares a WaitGroup identity: a name and its initial
// counter. Group identities are program-level for the same reason as
// channels: a group passed as an argument denotes the same identity.
type GroupDecl struct {
	Name    string
	Counter int
}

// Program is the model's input.
type Program struct {
	Functions   []Func
	Channels    []ChanDecl
	Groups      []GroupDecl
	Unsupported []string // shapes the frontend could not model
	// UnsupportedByFunc attributes unsupported shapes to the function
	// that produced them ("" for program-level shapes). Callers use it
	// to localise: an unsupported construct in one function must not
	// discard a violation or check for an unrelated site (#92 CC-011).
	UnsupportedByFunc map[string][]string
	// PlanOutcomes reports, per supplied ReleasePlan, whether the plan
	// was applied to this program.
	PlanOutcomes []PlanOutcome
}

// Options bounds the verification. Every bound is enforced: a schedule
// that crosses one is cut, and the verdict is then neither Sound nor
// Complete and names the bound in Verdict.Truncated.
type Options struct {
	MaxGoroutines   int // goroutines created in one schedule, including main; 0 = default
	MaxChannelDepth int // deepest channel capacity the run may claim to cover; 0 = default
	MaxSteps        int // instructions executed along one schedule (not the whole exploration); 0 = default
	MaxAlloc        int // object identities allocated along one schedule; 0 = default
	MaxStates       int // distinct states visited in the whole exploration; 0 = default
}

func (o Options) withDefaults() Options {
	if o.MaxGoroutines == 0 {
		o.MaxGoroutines = 4
	}
	if o.MaxChannelDepth == 0 {
		o.MaxChannelDepth = 1
	}
	if o.MaxSteps == 0 {
		o.MaxSteps = 2000
	}
	if o.MaxAlloc == 0 {
		o.MaxAlloc = 64
	}
	if o.MaxStates == 0 {
		o.MaxStates = 200000
	}
	return o
}

// Bounds records the bounds used for one verification run. StepsTaken is
// the total number of transitions executed over the whole exploration (all
// schedules together); MaxSteps bounds one schedule.
type Bounds struct {
	MaxGoroutines   int `json:"max_goroutines"`
	MaxChannelDepth int `json:"max_channel_depth"`
	MaxSteps        int `json:"max_steps"`
	MaxAlloc        int `json:"max_alloc"`
	StepsTaken      int `json:"steps_taken"`
	Schedules       int `json:"schedules"`
}

// Violation is one found safety violation, with the replayable trace.
type Violation struct {
	Code  string   // use_after_free, double_release, outstanding_obligation, ...
	Msg   string   // human readable description
	Obj   string   // object ID or name of the implicated object
	Hint  string   // what again would need to be checked
	Trace []string // the replayable execution trace
}

// Verdict is the model checker's output.
type Verdict struct {
	Sound       bool        // true if no violations were found, no unsupported shapes remained and no bound cut the exploration
	Errors      []Violation // violations per violating schedule
	Unsupported []string    // operations or shapes the frontend could not model
	Bounds      Bounds      // verification bounds that were applied
	Complete    bool        // true if the schedule space was fully explored within bounds
	Truncated   []string    // the bounds that cut the exploration short (empty when Complete)
}
