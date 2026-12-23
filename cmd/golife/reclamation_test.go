package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/coverage"
)

// The issue #128 report through the command line, in both formats.
func TestCoverageReclamationCLI(t *testing.T) {
	dir := filepath.Join("testdata", "reclamation128") // the CLI runs in the repository root
	var rep struct {
		Reclamation *coverage.Reclamation `json:"reclamation"`
	}
	if err := json.Unmarshal([]byte(mustCLI(t, "coverage", "-reclamation", "-format=json", "-dir", dir, ".")), &rep); err != nil {
		t.Fatal(err)
	}
	rc := rep.Reclamation
	if rc == nil || rc.Baseline.Sites == 0 || len(rc.Blockers) == 0 || len(rc.Obligations) == 0 {
		t.Fatalf("no reclamation section: %+v", rc)
	}
	for _, s := range rc.Sites {
		if s.AuthorisesReclamation {
			t.Errorf("%s authorises reclamation", s.AllocationID)
		}
		if s.Primary == coverage.ReclaimUnresolved && len(s.Obligations) == 0 {
			t.Errorf("%s is unresolved and lists no failed condition", s.AllocationID)
		}
	}

	text := mustCLI(t, "coverage", "-reclamation", "-dir", dir, ".")
	for _, want := range []string{
		"Deterministic reclamation feasibility (weighted by sites)",
		"Candidates are inferred boundaries; none authorises reclamation",
		"Outstanding obligations (", "All contributing blockers (", "  allocation_eliminated ", "  compiler_stack_placed ",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("text report lacks %q", want)
		}
	}
	section := text[strings.Index(text, "Outstanding obligations ("):]
	if !strings.Contains(section[:strings.Index(section, "All contributing")], "  "+rc.Obligations[0].Class) {
		t.Errorf("obligations table lacks its first row %s", rc.Obligations[0].Class)
	}
	if without := mustCLI(t, "coverage", "-dir", dir, "."); strings.Contains(without, "Deterministic reclamation") {
		t.Error("the section is opt-in")
	}
}
