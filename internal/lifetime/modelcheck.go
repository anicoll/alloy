package lifetime

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/anicoll/alloy/internal/allocid"
	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/model"
	"github.com/anicoll/alloy/internal/model/frontend"
)

// Per-site independent-verification outcomes (issue #9 §2 integration).
// Fail closed: a site is model_checked only when the bounded model
// checker is sound and complete on the modelled program and the site
// was matched to a modelled allocation. Unsupported programs mark
// every site model_unsupported; a localised model violation downgrades
// a candidate to unknown.
const (
	VerificationModelChecked     = "model_checked"
	VerificationModelViolation   = "model_violation"
	VerificationModelUnsupported = "model_unsupported"
	VerificationNotModelled      = "not_modelled"
	// VerificationModelScopeEnd is retained for assurance reporting of
	// older reports; applyModelCheck no longer emits it: plans are now
	// applied to the model, and an unapplied plan is model_unsupported.
	VerificationModelScopeEnd = "model_scope_end_only"
)

// ModelCheckReport summarises the independent bounded verification of
// the whole modelled program. It is evidence about the modelled
// subset within Options bounds, not a general proof of soundness.
type ModelCheckReport struct {
	Sound    bool `json:"sound"`
	Complete bool `json:"complete"`
	// Truncated names the bounds that cut the exploration short.
	Truncated   []string          `json:"truncated,omitempty"`
	Bounds      model.Bounds      `json:"bounds"`
	Violations  []model.Violation `json:"violations,omitempty"`
	Unsupported []string          `json:"unsupported,omitempty"`
	Gaps        []string          `json:"gaps,omitempty"`
	// Verdict reads sound/complete together with the unsupported list:
	// bounded_verified, unsupported, incomplete or violations. `complete`
	// alone means the explored schedule space was exhausted, not that the
	// program was verified.
	Verdict string `json:"verdict"`
	// ViolationsDiscarded counts model violations not applied to any site
	// because the model is partial (#92 CC-011).
	ViolationsDiscarded int `json:"violations_discarded"`
}

// modelKey normalises a lifetime position (/abs/file.go:12:3) and a
// frontend position (file.go:12:3) to the same allocid key: the file
// reduced to its base name (the frontend is keyed by base name, and
// this check only runs for exactly one root package), with line and
// column preserved. A position with no column keeps Column 0, which
// allocid treats as unknown in a join. It returns false for strings
// that are not positions.
func modelKey(position string) (allocid.ID, bool) {
	id, ok := allocid.ParsePositionString(position)
	if !ok || id.Synthetic() {
		return allocid.ID{}, false
	}
	id.File = filepath.Base(id.File)
	return id, true
}

// applyModelCheck runs the independent model checker over the root
// package source and annotates each site in place. A candidate whose
// allocation is localised in a shadow violation is downgraded to
// unknown (tracing-GC fallback) with a model_checker_violation
// reason; unsupported/incomplete verification never marks a site
// checked.
func applyModelCheck(prog *load.Program, sites []SiteReport) *ModelCheckReport {
	rep := &ModelCheckReport{}
	setAll := func(status, detail string) {
		for i := range sites {
			sites[i].Verification = status
			sites[i].VerificationDetail = detail
		}
	}
	if prog == nil || len(prog.Packages) != 1 {
		detail := "independent model checker requires exactly one root package"
		rep.Gaps = append(rep.Gaps, detail)
		rep.Unsupported = append(rep.Unsupported, detail)
		setAll(VerificationModelUnsupported, detail)
		return rep
	}

	files := map[string]string{}
	for _, path := range prog.Packages[0].GoFiles {
		data, err := os.ReadFile(path)
		if err != nil {
			detail := fmt.Sprintf("read source for model checker: %v", err)
			rep.Gaps = append(rep.Gaps, detail)
			rep.Unsupported = append(rep.Unsupported, detail)
			setAll(VerificationModelUnsupported, detail)
			return rep
		}
		files[filepath.Base(path)] = string(data)
	}

	// Consume the analyser's proposed release points: the model must
	// evaluate the plan under check, not its own scope-end proposal
	// (#117 B3/VER-001). Sites with no Releases keep scope-end checking.
	var plans []model.ReleasePlan
	for _, s := range sites {
		if len(s.Releases) == 0 {
			continue
		}
		plan := model.ReleasePlan{AllocationPos: s.Position}
		for _, r := range s.Releases {
			plan.Releases = append(plan.Releases, model.PlanRelease{
				Function: r.Function,
				AfterPos: r.Position,
				Kind:     r.Kind,
			})
		}
		plans = append(plans, plan)
	}
	modelProg, _ := frontend.TranslateWithPlans(files, plans)
	verdict := model.Verify(modelProg, model.Options{})
	shadow := model.ShadowRun(modelProg, model.Options{})
	planApplied := map[allocid.PositionKey]bool{}
	planReason := map[allocid.PositionKey]string{}
	for _, oc := range modelProg.PlanOutcomes {
		if id, ok := modelKey(oc.AllocationPos); ok {
			planApplied[id.PositionKey()] = oc.Applied
			planReason[id.PositionKey()] = oc.Reason
		}
	}
	rep.Sound = verdict.Sound
	rep.Complete = verdict.Complete
	rep.Truncated = append([]string{}, verdict.Truncated...)
	rep.Bounds = verdict.Bounds
	rep.Violations = verdict.Errors
	rep.Unsupported = append([]string{}, modelProg.Unsupported...)
	rep.Gaps = append(rep.Gaps, shadow.Gaps...)

	// Count distinct static allocations in the modelled program by
	// position. This is a static count over modelProg's OpAlloc
	// instructions, not a count of shadow events: one site allocated
	// repeatedly must not look ambiguous, while two allocation
	// instructions at one position (different columns) must. The
	// join is exact only for a position with exactly one static
	// allocation; more than one is ambiguous and fails closed.
	allocCounts := map[allocid.PositionKey]int{}
	for _, fn := range modelProg.Functions {
		for _, in := range fn.Instrs {
			if in.Op != model.OpAlloc {
				continue
			}
			if id, ok := modelKey(in.Pos); ok {
				allocCounts[id.PositionKey()]++
			}
		}
	}
	allocPosByObj := map[int]string{}
	for _, ev := range shadow.Events {
		if ev.Kind == "alloc" {
			allocPosByObj[ev.ObjectID] = ev.Pos
		}
	}
	// Sites localised in a shadow violation.
	violatedDetail := map[allocid.PositionKey]string{}
	for _, v := range shadow.Violations {
		pos := v.AllocationPos
		if pos == "" {
			if id, err := strconv.Atoi(strings.TrimPrefix(v.Object, "#")); err == nil {
				pos = allocPosByObj[id]
			}
		}
		id, ok := modelKey(pos)
		if !ok {
			continue
		}
		key := id.PositionKey()
		if _, seen := violatedDetail[key]; !seen {
			violatedDetail[key] = v.Code + ": " + v.Message
		}
	}

	// relevantUnsupported reports whether an unsupported construct was
	// recorded for the allocating function or for any function holding
	// one of the site's release points. Unsupported shapes elsewhere do
	// not affect this site's check (#92 CC-011 localisation).
	relevantUnsupported := func(site *SiteReport) bool {
		fns := []string{site.Function}
		for _, r := range site.Releases {
			fns = append(fns, r.Function)
		}
		for fnKey, msgs := range modelProg.UnsupportedByFunc {
			if len(msgs) == 0 {
				continue
			}
			if fnKey == "" {
				return true
			}
			for _, fn := range fns {
				if fn == fnKey || strings.HasSuffix(fn, "."+fnKey) {
					return true
				}
			}
		}
		return false
	}

	for i := range sites {
		site := &sites[i]
		key, hasKey := allocid.ID{}, false
		if id, ok := modelKey(site.Position); ok {
			key, hasKey = id, true
		}
		// A site joins only when exactly one static modelled
		// allocation sits at its position. Zero is not modelled;
		// more than one is ambiguous and is reported as unsupported
		// below, never resolved by picking one.
		matched := hasKey && allocCounts[key.PositionKey()] == 1
		ambiguous := hasKey && allocCounts[key.PositionKey()] > 1
		hasPlan := len(site.Releases) > 0
		switch {
		case ambiguous:
			site.Verification = VerificationModelUnsupported
			site.VerificationDetail = "multiple modelled allocations at " + site.Position + "; the join is ambiguous, so this site is not checked"
		case hasPlan && hasKey && !planApplied[key.PositionKey()]:
			// The analyser's plan could not be mapped onto the
			// modelled program uniquely. The scope-end proposal the
			// model evaluated is not this plan, so the site is not
			// checked against its own release point.
			site.Verification = VerificationModelUnsupported
			site.VerificationDetail = "analyser release plan not applied to the modelled program: " + planReason[key.PositionKey()]
		case hasKey && violatedDetail[key.PositionKey()] != "":
			// A violation localised to this allocation downgrades the
			// candidate even when unrelated constructs are unsupported
			// elsewhere (#92 CC-011): a confirmed counterexample is
			// never discarded because another part of the program was
			// not modelled.
			site.Verification = VerificationModelViolation
			site.VerificationDetail = violatedDetail[key.PositionKey()]
			if site.Decision == DecisionCandidate {
				site.Decision = DecisionUnknown
				site.Strategy = StrategyTracingGC
				site.Properties = unknownProperties()
				site.Release = nil
				site.Releases = nil
				site.PendingChecks = nil
				site.Reasons = append(site.Reasons, Reason{
					Code:     "model_checker_violation",
					Detail:   violatedDetail[key.PositionKey()],
					Position: site.Position,
				})
			}
		case relevantUnsupported(site):
			// An unsupported construct in the allocating function or a
			// release-point function may affect this allocation, so a
			// successful conclusion is withheld. (Violations above
			// already took precedence.)
			site.Verification = VerificationModelUnsupported
			site.VerificationDetail = "independent model checker reported unsupported constructs in the allocating or release function; not checked"
		case verdict.Sound && verdict.Complete && matched:
			// With a plan applied, the model evaluated the analyser's
			// own release points; without a plan it evaluated its
			// scope-end proposal, which is the only release a
			// non-candidate site has.
			site.Verification = VerificationModelChecked
			if hasPlan {
				site.VerificationDetail = "bounded model checker sound and complete within bounds for the analyser's release plan"
			} else {
				site.VerificationDetail = "bounded model checker sound and complete within bounds for modelled allocation"
			}
		case verdict.Sound && verdict.Complete:
			site.Verification = VerificationNotModelled
			site.VerificationDetail = "site not represented as an allocation in the modelled program"
		default:
			site.Verification = VerificationModelUnsupported
			site.VerificationDetail = "model checker did not establish soundness within bounds; not checked"
		}
	}
	return rep
}
