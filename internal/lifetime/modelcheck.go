package lifetime

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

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

var (
	posLineColRe = regexp.MustCompile(`^(.*):([0-9]+):([0-9]+)$`)
	posLineRe    = regexp.MustCompile(`^(.*):([0-9]+)$`)
)

// posKey normalises lifetime positions (/abs/file.go:12:3) and
// frontend positions (file.go:12) to base-name:line for matching.
func posKey(position string) (string, bool) {
	position = strings.TrimSpace(position)
	if m := posLineColRe.FindStringSubmatch(position); m != nil {
		return filepath.Base(m[1]) + ":" + m[2], true
	}
	if m := posLineRe.FindStringSubmatch(position); m != nil {
		return filepath.Base(m[1]) + ":" + m[2], true
	}
	return "", false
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

	// Sites matched to a modelled allocation (by file:line).
	allocKeys := map[string]bool{}
	allocPosByObj := map[int]string{}
	for _, ev := range shadow.Events {
		if ev.Kind != "alloc" {
			continue
		}
		allocPosByObj[ev.ObjectID] = ev.Pos
		if key, ok := posKey(ev.Pos); ok {
			allocKeys[key] = true
		}
	}
	// Sites localised in a shadow violation.
	violatedDetail := map[string]string{}
	for _, v := range shadow.Violations {
		pos := v.AllocationPos
		if pos == "" {
			if id, err := strconv.Atoi(strings.TrimPrefix(v.Object, "#")); err == nil {
				pos = allocPosByObj[id]
			}
		}
		key, ok := posKey(pos)
		if !ok {
			continue
		}
		if _, seen := violatedDetail[key]; !seen {
			violatedDetail[key] = v.Code + ": " + v.Message
		}
	}

	for i := range sites {
		site := &sites[i]
		key, hasKey := posKey(site.Position)
		matched := hasKey && allocKeys[key]
		switch {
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
		case hasKey && violatedDetail[key] != "":
			site.Verification = VerificationModelViolation
			site.VerificationDetail = violatedDetail[key]
			if site.Decision == DecisionCandidate {
				site.Decision = DecisionUnknown
				site.Strategy = StrategyTracingGC
				site.Properties = unknownProperties()
				site.Release = nil
				site.Releases = nil
				site.PendingChecks = nil
				site.Reasons = append(site.Reasons, Reason{
					Code:     "model_checker_violation",
					Detail:   violatedDetail[key],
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
