package nativeshadow

// Seeded faults of the release plan (issue #172). They change which object a
// planned release ends, never what the program does or how its accesses are
// observed, and they report nothing themselves: the ordinary checks have to
// notice. Releases that rest on the end of a scope are left alone.
const (
	// PlanDuplicate makes every planned release twice.
	PlanDuplicate = "duplicate"
	// PlanWrongInstance releases, instead of the planned object, the live
	// object that its allocation site made last before or after it.
	PlanWrongInstance = "wrong-instance"
	// PlanStaleGeneration names the first generation of the site in every
	// planned release, as a plan would whose generation is never advanced.
	PlanStaleGeneration = "stale-generation"
)

// PlanFaults lists the faults SeedPlan knows.
var PlanFaults = []string{PlanDuplicate, PlanWrongInstance, PlanStaleGeneration}

// SeedPlan makes the tracker get every planned release wrong in one way. For
// verification only.
func (tr *Tracker) SeedPlan(fault string) *Tracker {
	tr.planFault = fault
	return tr
}

// planned makes a release that the plan proposed for object id, with the
// seeded fault if there is one (caller holds the mutex).
func (tr *Tracker) planned(id int, pos string) {
	a := tr.objs[id]
	if a == nil || tr.planFault == "" {
		tr.release(id, pos)
		return
	}
	target := id
	switch tr.planFault {
	case PlanDuplicate:
		tr.release(id, pos)
		tr.planFaults++
	case PlanWrongInstance:
		best := 0
		for other, o := range tr.objs {
			if other != id && o.SiteID == a.SiteID && o.State == StateLive && other > best {
				best = other
			}
		}
		if best > 0 {
			target = best
		}
	case PlanStaleGeneration:
		for other, o := range tr.objs {
			if o.SiteID == a.SiteID && other < target {
				target = other
			}
		}
	}
	if target != id {
		tr.planFaults++
		if o := tr.objs[target]; o.Rule == "" {
			o.Rule = a.Rule
		}
	}
	tr.release(target, pos)
}

// finishFault notes a seed that changed no release: finding nothing then says
// nothing about the checks.
func (tr *Tracker) finishFault() {
	if tr.planFault != "" && tr.planFaults == 0 {
		tr.hb.noteGap("the seeded plan fault " + tr.planFault + " changed no release")
	}
}

// AfterCall returns the result of a call after running then. Go evaluates the
// calls of an expression in order, so then runs before any later call.
func AfterCall[T any](result T, then func()) T {
	then()
	return result
}
