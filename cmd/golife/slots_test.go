package main

import (
	"encoding/json"
	"github.com/anicoll/alloy/internal/testexec"
	"path/filepath"
	"strings"
	"testing"
)

// golife slots end to end: the JSON report separates eligible stores from
// blocked ones with a reason, and the text report says the same.
func TestSlotsCommandReportsEligibilityAndBlockers(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the CLI")
	}
	bin := buildGolife(t)
	dir := filepath.Join("..", "..", "testdata", "slotgen")
	raw, err := testexec.Command(bin, "slots", "-format=json", "-dir", dir, ".").Output()
	if err != nil {
		t.Fatal(err)
	}
	var rep struct {
		Summary struct{ Roots, Stores, Eligible, Evictions int }
		Sites   []struct {
			Function string
			Eligible []string `json:"eligible_strategies"`
			Blockers []struct{ Code string }
		}
	}
	if err := json.Unmarshal(raw, &rep); err != nil {
		t.Fatal(err)
	}
	if rep.Summary.Eligible != 9 || rep.Summary.Evictions != 2 || rep.Summary.Stores != 26 {
		t.Errorf("summary: %+v", rep.Summary)
	}
	for _, s := range rep.Sites {
		if strings.HasSuffix(s.Function, ".PutReturned") {
			if len(s.Eligible) != 0 || len(s.Blockers) == 0 || s.Blockers[0].Code != "reader_returns_alias" {
				t.Errorf("a store whose slot is returned to callers must be blocked: %+v", s)
			}
		}
	}
	text, err := testexec.Command(bin, "slots", "-dir", dir, ".").Output()
	if err != nil || !strings.Contains(string(text), "ELIGIBLE") || !strings.Contains(string(text), "blocked by: reader_returns_alias") {
		t.Fatalf("text report: %v\n%s", err, text)
	}
}
