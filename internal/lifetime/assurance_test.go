package lifetime

import "testing"

// #92 closeout RPT-001/007: the basis of a verdict is derived from its final
// decision and verification, and a candidate never authorises reclamation.
func TestAssuranceBasis(t *testing.T) {
	pend := []string{"panic_cleanup", "lowered_pointer_liveness"}
	cases := []struct {
		name    string
		site    SiteReport
		basis   string
		checked bool
	}{
		{"unverified candidate", SiteReport{Decision: DecisionCandidate, Verification: VerificationModelUnsupported, PendingChecks: pend}, BasisStaticallyInferred, false},
		{"model checked", SiteReport{Decision: DecisionCandidate, Verification: VerificationModelChecked, PendingChecks: pend}, BasisBoundedVerified, true},
		{"scope end only", SiteReport{Decision: DecisionCandidate, Verification: VerificationModelScopeEnd, PendingChecks: pend}, BasisIncomplete, false},
		{"trusted contract wins over a model check", SiteReport{Decision: DecisionCandidate, Verification: VerificationModelChecked, ConditionalOn: []string{"c"}, PendingChecks: pend}, BasisConditional, false},
		{"conditional iteration", SiteReport{Decision: DecisionIterationCandidate, Properties: Properties{LifetimeSafety: PropertyConditional}}, BasisConditional, false},
		{"unknown", SiteReport{Decision: DecisionUnknown, Verification: VerificationModelUnsupported}, BasisUnknown, false},
	}
	for _, c := range cases {
		a := assuranceOf(&c.site)
		if a.Basis != c.basis || a.IndependentlyChecked != c.checked || a.AuthorisesReclamation {
			t.Errorf("%s: got %+v, want basis %s checked %v", c.name, a, c.basis, c.checked)
		}
		if a.Pending == nil || len(a.Pending) != len(c.site.PendingChecks) {
			t.Errorf("%s: pending obligations must be carried: %+v", c.name, a.Pending)
		}
	}
	sum := summariseVerification([]SiteReport{
		{Decision: DecisionCandidate, Verification: VerificationModelUnsupported, PendingChecks: pend, Assurance: Assurance{Basis: BasisStaticallyInferred, Pending: pend}},
	})
	if sum.Basis[BasisUnknown] != 0 || len(sum.Basis) != len(AssuranceBases) || sum.PendingObligations != 2 || sum.ModelUnsupported != 1 || sum.AuthorisesReclamation {
		t.Errorf("summary: %+v", sum)
	}
}
