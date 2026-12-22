package coverage

import (
	"strings"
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

// A moved variable reported at another position, by line alone, or qualified
// by the package it was inlined from, still counts against every variable of
// its name.
func TestCompilerViewCollectsMovedNames(t *testing.T) {
	diags, err := ParseEscapeDiagnostics(strings.NewReader("./main.go:9:3: moved to heap: x\n./main.go:12: moved to heap: y\n./main.go:14:7: moved to heap: dep.z\n./main.go:15: other text\n"))
	if err != nil {
		t.Fatal(err)
	}
	v := newCompilerView(&load.Program{Options: load.Options{Dir: "/m"}}, diags, true)
	if len(diags) != 3 || len(v.moved) != 3 || !v.moved["x"] || !v.moved["y"] || !v.moved["z"] {
		t.Errorf("moved %v from %+v", v.moved, diags)
	}
}
