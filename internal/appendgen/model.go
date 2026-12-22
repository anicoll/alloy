// Package appendgen models how ownership of a slice's backing storage
// evolves as the slice grows (issue #75).
//
// A slice header and the storage it points at are different things: an
// append either reuses the existing backing array or allocates a replacement
// and copies into it, and headers pointing at the old array may survive.
// This package represents the storage as generations, independently of the
// headers that refer to it:
//
//   - An in-place append keeps the same generation.
//   - A replacing append creates a new generation whose Previous edge names
//     the generation it was copied from.
//   - When the analysis cannot tell, the result may be either, so both
//     possibilities are kept (the new generation and every operand
//     generation). Growth is never assumed to always or never reallocate.
//   - An append in a loop is one abstract generation standing for an
//     unbounded number of dynamic ones; a Previous cycle marks it
//     LoopCarried, which is the widening that keeps the state finite.
//
// Nothing here changes a program or deallocates anything. The report says
// which previous generations are dead, retained or escaped, and which
// transformation strategies the facts would permit; later stages consume it.
package appendgen

// SchemaVersion is the report JSON schema version.
const SchemaVersion = 1

// Class says what an append does to the backing storage.
type Class string

// Append classes.
const (
	AppendInPlace    Class = "append_in_place"
	AppendReplaces   Class = "append_replaces_storage"
	AppendMayReplace Class = "append_may_replace_storage"
)

// Fact codes recorded for an append site. They are facts, not verdicts:
// each is either established or absent.
const (
	PreviousDead     = "previous_generation_dead"
	PreviousRetained = "previous_generation_retained"
	PreviousEscaped  = "previous_generation_escaped"
	CapObservable    = "capacity_observable"
	GrowthUnknown    = "growth_bound_unknown"
	OverlapUnknown   = "generation_overlap_unknown"
	ResultEscapes    = "result_escapes"
	// SourceOverlaps: the appended elements are read from storage the
	// destination shares (append(x, x...), append(x[:0], x[2:]...)).
	SourceOverlaps = "source_overlaps_destination"
)

// Strategy names a transformation the facts would permit. Eligibility is
// reported only; GenerationRetirement is record-only and never causes a
// deallocation.
type Strategy string

// Strategies, matching issue #75 section 7.
const (
	CapacityPreallocation Strategy = "capacity_preallocation" // A
	GrowthReuse           Strategy = "growth_reuse"           // B
	GenerationRetirement  Strategy = "generation_retirement"  // C (record only)
	BoundedRotation       Strategy = "bounded_rotation"       // D (research, never eligible)
)

// Generation kinds.
const (
	KindAllocation = "allocation" // make or a literal
	KindAppend     = "append"     // created by a replacing append
	KindNil        = "nil"        // no storage
	KindBorrowed   = "borrowed"   // parameter or captured value: owned elsewhere
	KindUnknown    = "unknown"    // result of a call, load, field or other
)

// Abstract is a length or capacity known at analysis time.
type Abstract struct {
	Known bool  `json:"known"`
	Value int64 `json:"value,omitempty"`
}

// Generation is one backing allocation (or, when LoopCarried, the summary of
// many dynamic ones created by the same site).
type Generation struct {
	ID          string   `json:"id"`
	Kind        string   `json:"kind"`
	Function    string   `json:"function"`
	Position    string   `json:"position,omitempty"`
	Previous    []string `json:"previous,omitempty"`
	LoopCarried bool     `json:"loop_carried,omitempty"`
	Length      Abstract `json:"length"`
	Capacity    Abstract `json:"capacity"`
	// Owner is "exclusive" when this function allocated the storage and
	// nothing else is known to share it, otherwise "borrowed" or "unknown".
	Owner string `json:"owner"`
}

// Alias is a value that may keep a previous generation reachable.
type Alias struct {
	Kind     string `json:"kind"` // header, reslice, merge, interior_pointer
	Value    string `json:"value"`
	Position string `json:"position,omitempty"`
	Use      string `json:"use,omitempty"` // how it is used after the append
}

// Blocker is a reason a strategy is not permitted.
type Blocker struct {
	Strategy Strategy `json:"strategy"`
	Code     string   `json:"code"`
	Detail   string   `json:"detail,omitempty"`
}

// Site is the analysis of one append call.
type Site struct {
	ID       string `json:"id"`
	Function string `json:"function"`
	Position string `json:"position"`
	InLoop   bool   `json:"in_loop,omitempty"`
	Class    Class  `json:"class"`
	// Operand is the generations the grown slice may refer to; Result is the
	// generations the appended slice may refer to.
	Operand []string `json:"operand_generations,omitempty"`
	Result  []string `json:"result_generations,omitempty"`
	// Created is the generation this site creates when it replaces storage.
	Created string `json:"created_generation,omitempty"`
	// Facts are the codes above that hold for this site.
	Facts []string `json:"facts"`
	// SurvivingAliases are the values that keep a previous generation
	// reachable after the append.
	SurvivingAliases []Alias `json:"surviving_aliases,omitempty"`
	// ResultOwner is who owns the storage the result refers to.
	ResultOwner string     `json:"result_owner"`
	Eligible    []Strategy `json:"eligible_strategies"`
	Blockers    []Blocker  `json:"blockers,omitempty"`
	// Chain is the position of every append that grows the same variable. The
	// growth-reuse decision holds for a rewrite that replaces all of them.
	Chain []string `json:"-"`
}

// Summary counts the report.
type Summary struct {
	Appends           int `json:"appends"`
	InPlace           int `json:"in_place"`
	Replaces          int `json:"replaces"`
	MayReplace        int `json:"may_replace"`
	InLoop            int `json:"in_loop"`
	LoopCarriedGens   int `json:"loop_carried_generations"`
	PreviousDead      int `json:"previous_dead"`
	PreviousRetained  int `json:"previous_retained"`
	PreviousEscaped   int `json:"previous_escaped"`
	CapObservable     int `json:"capacity_observable"`
	EligibleGrowthReu int `json:"eligible_growth_reuse"`
	EligiblePrealloc  int `json:"eligible_capacity_preallocation"`
	EligibleRetire    int `json:"eligible_generation_retirement"`
}

// Report is the result of analysing a program.
type Report struct {
	SchemaVersion int          `json:"schema_version"`
	Tool          string       `json:"tool_version"`
	Generations   []Generation `json:"generations"`
	Sites         []Site       `json:"sites"`
	Summary       Summary      `json:"summary"`
}
