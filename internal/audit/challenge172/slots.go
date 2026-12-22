package challenge172

import (
	"errors"
	"slices"
	"strings"
)

// A tree may switch the slots strategy off: -slots is accepted, and every slot
// site is declined with the reason strategyDisabled unless the environment says
// unsafeSlots=1. The harness removes the variable from everything it starts and
// gives it to golife and alloy only when it was set to 1 for the harness itself;
// all records of such a run are labelled.
const (
	strategyDisabled = "strategy_disabled"
	unsafeSlots      = "ALLOY_UNSAFE_SLOTS"

	slotsDisabled = "slots: disabled"
)

var errSwitchedOff = errors.New("not shown by this run, because slots are disabled; ask again with " + unsafeSlots + "=1")

// scrubbed is an environment without the switch.
func scrubbed(env []string) []string {
	return slices.DeleteFunc(slices.Clone(env), func(v string) bool { return strings.HasPrefix(v, unsafeSlots+"=") })
}

// SlotsState says in one line how the slots strategy stood in a run, and lists
// what contradicts it: once one site is declined because slots are switched
// off, no slot may be rewritten anywhere and every slots program is declined. The
// reason says so only at a slot: judge fails a site of another strategy that is
// declined with it. Records read from a file know the reason of the case's own
// site only, so there the strategy of the case decides.
func SlotsState(recs []Record) (state string, bad []string) {
	unsafe, off, slots := false, false, false
	for _, r := range recs {
		if r.Kind == "rewrite" {
			unsafe = unsafe || r.Unsafe
			off = off || r.slotsOff || r.ExecutionStatus == Disabled || r.Strategy == "slots" && strings.Contains(r.ToolReason, strategyDisabled)
			slots = slots || r.Strategy == "slots"
		}
	}
	switch {
	case unsafe:
		return "slots: UNSAFE, " + unsafeSlots + "=1 was passed on to the tools", nil
	case !slots && !off:
		return "slots: not checked", nil
	case !off:
		return "slots: enabled", nil
	}
	for _, r := range recs {
		if r.Kind == "rewrite" && (r.slotsUsed || r.AppliedStrategy == "slots" || r.Strategy == "slots" && r.ExecutionStatus == Transformed) {
			bad = append(bad, r.Corpus+"/"+r.Case+", "+r.Tool+", "+r.Mode+": a slot was rewritten, while other sites are declined as "+strategyDisabled)
		}
	}
	return slotsDisabled, bad
}
