package lifetime

import (
	"fmt"
	"strings"
)

// Assurance bases: the evidence class a site's verdict actually rests on
// (#92 closeout, RPT-001/003/007). They sit beside the existing decision and
// properties fields, which keep their names and values; a "proven" property
// is read through its basis.
const (
	// BasisStaticallyInferred: Alloy's own flow analysis, relative to the
	// modelled subset, with nothing independent run on the site.
	BasisStaticallyInferred = "statically_inferred"
	// BasisStaticallyEstablishedInModel: every obligation discharged inside
	// the supported model with no pending check and no assumption. No site
	// reaches this today (every candidate lists pending checks), so it is
	// never assigned: it is kept so the vocabulary is complete.
	BasisStaticallyEstablishedInModel = "statically_established_in_model"
	// BasisConditional: holds only under listed trusted assumptions.
	BasisConditional = "conditional_on_trusted_assumptions"
	// BasisBoundedVerified: the independent bounded model check passed for
	// this site within its bounds.
	BasisBoundedVerified = "bounded_verified"
	// BasisNativeObserved: observed clean in one native execution. Static
	// analysis never assigns it; native reports use it.
	BasisNativeObserved = "native_observed"
	// BasisIncomplete: a verification step ran but did not evaluate the
	// plan under check.
	BasisIncomplete = "incomplete"
	// BasisUnsupported: the construct is outside what the verifier models.
	BasisUnsupported = "unsupported"
	// BasisUnknown: nothing is established for the site.
	BasisUnknown = "unknown"
)

// AssuranceBases lists every basis, so summaries always carry all keys.
var AssuranceBases = []string{
	BasisStaticallyInferred, BasisStaticallyEstablishedInModel, BasisConditional, BasisBoundedVerified,
	BasisNativeObserved, BasisIncomplete, BasisUnsupported, BasisUnknown,
}

// Assurance states how a site's verdict is supported. AuthorisesReclamation
// is always false: a candidate is a report, and no backend consumes it.
type Assurance struct {
	Basis                 string   `json:"basis"`
	IndependentlyChecked  bool     `json:"independently_checked"`
	Pending               []string `json:"pending"`
	AuthorisesReclamation bool     `json:"authorises_reclamation"`
}

// assuranceOf derives a site's assurance from its final decision and
// verification outcome (after the model check has run).
func assuranceOf(s *SiteReport) Assurance {
	a := Assurance{Pending: append([]string{}, s.PendingChecks...)}
	conditional := isConditional(s)
	switch {
	case s.Decision == DecisionUnknown:
		a.Basis = BasisUnknown
	case conditional:
		a.Basis = BasisConditional
	case s.Verification == VerificationModelChecked:
		a.Basis = BasisBoundedVerified
		a.IndependentlyChecked = true
	case s.Verification == VerificationModelScopeEnd:
		a.Basis = BasisIncomplete
	default:
		a.Basis = BasisStaticallyInferred
	}
	return a
}

// Qualifier is the text appended to a properties line, so "proven" is never
// printed without its basis, its pending obligations and whether anything
// independent ran.
func (a Assurance) Qualifier() string {
	n := len(a.Pending)
	switch a.Basis {
	case BasisUnknown:
		return "(unknown; nothing established)"
	case BasisConditional:
		return fmt.Sprintf("(conditional on trusted assumptions; %d pending; not independently checked)", n)
	case BasisBoundedVerified:
		return fmt.Sprintf("(bounded model check passed; %d pending)", n)
	case BasisIncomplete:
		return fmt.Sprintf("(inferred; %d pending; release plan not model-checked; not independently checked)", n)
	case BasisStaticallyEstablishedInModel:
		return "(established within the supported model; 0 pending)"
	}
	return fmt.Sprintf("(inferred; %d pending; not independently checked)", n)
}

// VerificationSummary counts sites by evidence basis so the totals that the
// per-site fields hide (pending obligations, trusted assumptions, model
// translations that did not verify) are visible in one place.
type VerificationSummary struct {
	Sites                     int            `json:"sites"`
	Basis                     map[string]int `json:"basis"`
	PendingObligations        int            `json:"pending_obligations"`
	PendingObligationSites    int            `json:"pending_obligation_sites"`
	TrustedAssumptionSites    int            `json:"trusted_assumption_sites"`
	IndependentlyCheckedSites int            `json:"independently_checked_sites"`
	ModelChecked              int            `json:"model_checked"`
	ModelViolation            int            `json:"model_violation"`
	ModelUnsupported          int            `json:"model_unsupported"`
	ModelScopeEndOnly         int            `json:"model_scope_end_only"`
	NotModelled               int            `json:"not_modelled"`
	// AuthorisesReclamation is always false: nothing here frees memory.
	AuthorisesReclamation bool `json:"authorises_reclamation"`
}

func summariseVerification(sites []SiteReport) VerificationSummary {
	v := VerificationSummary{Basis: map[string]int{}}
	for _, b := range AssuranceBases {
		v.Basis[b] = 0
	}
	for _, s := range sites {
		v.Sites++
		v.Basis[s.Assurance.Basis]++
		if n := len(s.Assurance.Pending); n > 0 {
			v.PendingObligations += n
			v.PendingObligationSites++
		}
		if isConditional(&s) {
			v.TrustedAssumptionSites++
		}
		if s.Assurance.IndependentlyChecked {
			v.IndependentlyCheckedSites++
		}
		switch s.Verification {
		case VerificationModelChecked:
			v.ModelChecked++
		case VerificationModelViolation:
			v.ModelViolation++
		case VerificationModelUnsupported:
			v.ModelUnsupported++
		case VerificationModelScopeEnd:
			v.ModelScopeEndOnly++
		case VerificationNotModelled:
			v.NotModelled++
		}
	}
	return v
}

// Line renders the summary for the text report.
func (v VerificationSummary) Line() string {
	var parts []string
	for _, b := range AssuranceBases {
		if n := v.Basis[b]; n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, b))
		}
	}
	basis := "none"
	if len(parts) > 0 {
		basis = strings.Join(parts, ", ")
	}
	return fmt.Sprintf("verification %d site(s): %s; %d pending obligation(s) across %d site(s); %d site(s) rest on trusted assumptions; %d site(s) model-unsupported (not verified); %d independently checked; candidates are report only, nothing is freed",
		v.Sites, basis, v.PendingObligations, v.PendingObligationSites, v.TrustedAssumptionSites, v.ModelUnsupported, v.IndependentlyCheckedSites)
}

// Verdict values for the whole-program model check.
const (
	ModelVerdictBoundedVerified = "bounded_verified"
	ModelVerdictUnsupported     = "unsupported"
	ModelVerdictIncomplete      = "incomplete"
	// ModelVerdictNoSites: nothing was modelled, so nothing was verified.
	ModelVerdictNoSites    = "no_sites"
	ModelVerdictViolations = "violations"
)

// modelVerdict classifies a whole-program model check so `complete` and
// `sound` are not read alone: unsupported constructs dominate.
func modelVerdict(mc *ModelCheckReport, sites int) string {
	switch {
	case len(mc.Unsupported) > 0:
		return ModelVerdictUnsupported
	case len(mc.Violations) > 0:
		return ModelVerdictViolations
	case sites == 0:
		return ModelVerdictNoSites
	case mc.Sound && mc.Complete && len(mc.Truncated) == 0:
		return ModelVerdictBoundedVerified
	}
	return ModelVerdictIncomplete
}

func finishModelVerdict(mc *ModelCheckReport, sites int) {
	mc.Verdict = modelVerdict(mc, sites)
	if len(mc.Unsupported) > 0 {
		mc.ViolationsDiscarded = len(mc.Violations)
	}
}

// isConditional reports whether a site rests on a trusted contract or an
// accepted assumption, whether recorded as a contract use or as the
// iteration analysis's conditional eligibility.
func isConditional(s *SiteReport) bool {
	if len(s.ConditionalOn) > 0 || s.Properties.LifetimeSafety == PropertyConditional {
		return true
	}
	return s.Iteration != nil && len(s.Iteration.Assumptions) > 0
}
