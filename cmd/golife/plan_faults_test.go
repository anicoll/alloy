package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/testexec"
)

func TestPlanFaultsAreValidWhereTheyActOnly(t *testing.T) {
	for _, tc := range []struct {
		mutate string
		modes  string
	}{
		{"duplicate", "analyser reclaim regions"},
		{"wrong-instance", "analyser reclaim regions"},
		{"stale-generation", "analyser reclaim regions"},
		{"after-call-2", "analyser reclaim regions"},
		{"after-call-0", ""},
		{"drop-alias=main.go:3", "analyser reclaim regions generations slots"},
		{"drop-alias=main.go", ""},
		{"drop_alias=main.go:3", ""},
		{"drop-summary=f", "analyser reclaim regions generations slots"},
		{"drop-summary=", ""},
		{"", "analyser scope reclaim regions generations slots"},
	} {
		for _, mode := range []string{"analyser", "scope", "reclaim", "regions", "generations", "slots", "other"} {
			want := strings.Contains(" "+tc.modes+" ", " "+mode+" ")
			if got := (nativePlan{mode: mode, mutate: tc.mutate}).valid(); got != want {
				t.Errorf("-plan=%s -plan-mutate=%s: valid %v, want %v", mode, tc.mutate, got, want)
			}
		}
	}
}

// A fault that names nothing in the program is an error of the command: it must
// not look like a fault that no check noticed.
func TestAFaultThatNamesNothingIsAnError(t *testing.T) {
	if testing.Short() {
		t.Skip("builds golife")
	}
	bin := buildGolife(t)
	dir := filepath.Join("..", "..", "testdata", "native_reclaim_ok")
	for _, args := range [][]string{
		{"reuse", "-fault-seed=drop_summary=nobody"},
		{"reuse", "-fault-seed=drop_alias=main.go:9999"},
		{"reuse", "-fault-seed=drop_alias"},
		{"run", "-shadow=native", "-plan=reclaim", "-plan-mutate=drop-summary=nobody"},
		{"run", "-shadow=native", "-plan=scope", "-plan-mutate=duplicate"},
		{"verify", "-differential", "-plan=reclaim", "-plan-mutate=drop-alias=main.go"},
	} {
		out, err := testexec.Command(bin, append(args, "-dir", dir, ".")...).CombinedOutput()
		if err == nil || !strings.Contains(string(out), "fault") && !strings.Contains(string(out), "nobody") && !strings.Contains(string(out), "plan-mutate") {
			t.Errorf("golife %s: want an error about the fault, got %v:\n%s", strings.Join(args, " "), err, out)
		}
	}
}
