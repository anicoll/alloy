package slotgen

import (
	"os"
	"slices"

	shared "github.com/anicoll/alloy/internal/analysis"
	"github.com/anicoll/alloy/internal/ownership"
)

// Slot reuse is switched off. Five review rounds in a row each found programs
// whose output it changes, and docs/audit/decision.md section 6 stops a flag in
// that case. The code stays for research; docs/research/171 has the history.

// UnsafeEnv, set to "1", lets the commands rewrite slot stores all the same. It
// is for the tests and the independent check of issue #172 only.
const UnsafeEnv = "ALLOY_UNSAFE_SLOTS"

// StrategyDisabled is the blocker of every store while the strategy is off.
const StrategyDisabled = "strategy_disabled"

const seeDocs = "docs/research/171"

// States of the strategy.
const (
	StateDisabled = "disabled"
	StateUnsafe   = "unsafe"
)

// Switch says whether the commands may rewrite slot stores. It is part of
// their JSON reports.
type Switch struct {
	State  string `json:"state"`
	Reason string `json:"reason"`
	See    string `json:"see"`
}

// String is the line that the commands print.
func (s Switch) String() string {
	if s.State == StateUnsafe {
		return "UNSAFE: " + UnsafeEnv + "=1 turns slot reuse on; it is known to change what programs do and is for verification only, see " + s.See
	}
	return "slot reuse (-slots) is switched off (" + s.Reason + "): no slot store is rewritten, see " + s.See
}

// CurrentSwitch is the one place that decides whether slot reuse is on.
func CurrentSwitch() Switch {
	if os.Getenv(UnsafeEnv) == "1" {
		return Switch{State: StateUnsafe, Reason: UnsafeEnv + "=1", See: seeDocs}
	}
	return Switch{State: StateDisabled, Reason: StrategyDisabled, See: seeDocs}
}

// ForCommand is the report that a command hands to the rewriter for -slots.
// While the strategy is off no store in it is eligible: each one, and its
// ownership decision, declines with StrategyDisabled before anything else.
func ForCommand(ctx *shared.Context, version string) *Report {
	sw := CurrentSwitch()
	if sw.State == StateUnsafe {
		rep := AnalyseForRewrite(ctx, version)
		rep.Switch = &sw
		return rep
	}
	// The test files could only decline more, and nothing is left to decline.
	rep := AnalyseWith(ctx, version)
	rep.Switch = &sw
	declined := map[*ownership.Decision]bool{}
	for i := range rep.Sites {
		s := &rep.Sites[i]
		s.Eligible = nil
		s.Blockers = slices.Insert(s.Blockers, 0, Blocker{Strategy: SlotReuse, Code: StrategyDisabled, Detail: "see " + seeDocs})
		if s.Decision != nil && !declined[s.Decision] {
			declined[s.Decision] = true // several stores can share one
			s.Decision.Decline(ownership.Obligation{Name: "strategy_enabled", Evidence: []string{seeDocs}, Blockers: []ownership.Blocker{{Name: StrategyDisabled, Source: "slotgen.switch", Position: s.Position}}})
		}
	}
	rep.Summary = Summary{}
	summarise(rep)
	return rep
}
