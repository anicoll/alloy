package coverage

import (
	"testing"

	"github.com/anicoll/alloy/internal/load"
)

// Ambiguous bytes take a lifetime class only when every candidate has it with
// the same evidence, and then carry everything any candidate still owes.
func TestSharedClassNeedsTheSameEvidence(t *testing.T) {
	a := ReclamationSite{Primary: ReclaimUniqueOwner, Evidence: EvidenceModelChecked, RetirementBoundary: "release_point", GCClass: "x", Obligations: []string{"p"}}
	b := a
	b.Obligations = []string{"p", "q"}
	if m, ok := sharedClass([]ReclamationSite{a, b}); !ok || m.Primary != ReclaimUniqueOwner || len(m.Obligations) != 2 {
		t.Errorf("same class and evidence: %+v %v", m, ok)
	}
	b.Evidence = EvidenceStatic
	if m, ok := sharedClass([]ReclamationSite{a, b}); ok {
		t.Errorf("mixed evidence credited: %+v", m)
	}
	u := ReclamationSite{Primary: ReclaimUnresolved, Evidence: EvidenceNone, PrimaryBlocker: "x", Blockers: []Blocker{{Code: "x"}}}
	v := ReclamationSite{Primary: ReclaimUnresolved, Evidence: EvidenceNone, PrimaryBlocker: "y", Blockers: []Blocker{{Code: "y"}}}
	if m, ok := sharedClass([]ReclamationSite{u, v}); !ok || m.PrimaryBlocker != "ambiguous_allocation_identity" || len(m.Blockers) != 2 {
		t.Errorf("unresolved for different reasons: %+v %v", m, ok)
	}
}

// Silence is a verdict only for a file golife itself had compiled with -m.
func TestCompilerViewSilenceNeedsACompiledFile(t *testing.T) {
	prog := &load.Program{Options: load.Options{Dir: "/m"}}
	diags := []EscapeDiagnostic{{Path: "/m/main.go", File: "main.go", Line: 3, Col: 1, Message: "can inline f", Kind: EscapeInline}}
	if v := newCompilerView(prog, diags, true); len(v.complete) != 0 {
		t.Errorf("a file outside the loaded packages counts as compiled: %v", v.complete)
	}
}
