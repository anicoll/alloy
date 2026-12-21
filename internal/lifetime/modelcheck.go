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
	// VerificationModelScopeEnd: the model is sound for its own scope-end
	// release, but the analyser's release point is elsewhere, so the model
	// did not evaluate the plan under check. Not a check of that plan.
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

	modelProg, _ := frontend.Translate(files)
	verdict := model.Verify(modelProg, model.Options{})
	shadow := model.ShadowRun(modelProg, model.Options{})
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
		switch {
		case ambiguous:
			site.Verification = VerificationModelUnsupported
			site.VerificationDetail = "multiple modelled allocations at " + site.Position + "; the join is ambiguous, so this site is not checked"
		case len(rep.Unsupported) > 0:
			// A partial model cannot faithfully localise violations:
			// its scope-end proposals may concern shapes it did not
			// model (e.g. closures). Fail closed as unsupported
			// without downgrading the inference candidate. (#92 CC-011:
			// blocking the candidate here too would reject
			// closure_spawn, whose violation is only the model's own
			// scope-end release racing the spawned closure; the model
			// cannot separate that from a real one until it evaluates
			// the analyser's release plan.)
			site.Verification = VerificationModelUnsupported
			site.VerificationDetail = "independent model checker reported unsupported constructs; not checked"
		case hasKey && violatedDetail[key.PositionKey()] != "":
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
		case verdict.Sound && verdict.Complete && matched && site.Decision == DecisionCandidate && !site.releaseAtScopeEnd:
			// The model releases at the allocating function's scope end;
			// it never evaluates this release plan. Awarding model_checked
			// would present an unchecked proof obligation as satisfied.
			site.Verification = VerificationModelScopeEnd
			site.VerificationDetail = "model checks release at the allocating function's scope end, not the analyser's release point; release plan not model-checked"
		case verdict.Sound && verdict.Complete && matched:
			site.Verification = VerificationModelChecked
			site.VerificationDetail = "bounded model checker sound and complete within bounds for modelled allocation"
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
