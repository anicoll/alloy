package lifetime_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/lifetime"
	"github.com/anicoll/alloy/internal/load"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Dir(filepath.Dir(wd))
}

func analyseFixture(t *testing.T, name string) *lifetime.Report {
	t.Helper()
	dir := filepath.Join(repoRoot(t), "testdata", name)
	prog, err := load.Load(load.Options{Dir: dir, Patterns: []string{"."}})
	if err != nil {
		t.Fatal(err)
	}
	return lifetime.Analyse(prog, "test")
}

// makeSliceSite returns the (first) make_slice site report.
func makeSliceSite(t *testing.T, rep *lifetime.Report) lifetime.SiteReport {
	t.Helper()
	for _, s := range rep.Sites {
		if s.Kind == "make_slice" {
			return s
		}
	}
	// Constant-size makes may lower to Alloc+Slice in SSA (loop fixture).
	for _, s := range rep.Sites {
		if s.InLoop {
			return s
		}
	}
	t.Fatalf("no make_slice/in-loop site in %+v", rep.Sites)
	return lifetime.SiteReport{}
}

func reasonCodes(s lifetime.SiteReport) string {
	codes := []string{}
	for _, r := range s.Reasons {
		codes = append(codes, r.Code)
	}
	for _, c := range s.Conditions {
		if !c.OK {
			codes = append(codes, c.Code)
		}
	}
	return strings.Join(codes, " ")
}

func TestTargetTransferCandidate(t *testing.T) {
	s := makeSliceSite(t, analyseFixture(t, "target_transfer"))
	if s.Decision != lifetime.DecisionCandidate {
		t.Fatalf("target: decision=%s reasons=%s conditions=%+v", s.Decision, reasonCodes(s), s.Conditions)
	}
	if s.Release == nil || !strings.Contains(s.Release.Function, "consume") {
		t.Fatalf("target: release=%+v, want release in consume", s.Release)
	}
	if s.Release.Kind != "load_scalar" {
		t.Fatalf("target: release kind=%q, want load_scalar", s.Release.Kind)
	}
	if len(s.PendingChecks) == 0 {
		t.Fatalf("target: candidate must list pending checks")
	}
}

func TestClosureSpawnCandidate(t *testing.T) {
	s := makeSliceSite(t, analyseFixture(t, "closure_spawn"))
	if s.Decision != lifetime.DecisionCandidate {
		t.Fatalf("closure_spawn: decision=%s reasons=%s conditions=%+v", s.Decision, reasonCodes(s), s.Conditions)
	}
	if s.Release == nil {
		t.Fatalf("closure_spawn: no release point")
	}
}

func TestMutantsUnknown(t *testing.T) {
	cases := []struct {
		fixture string
		want    string // substring expected in reason codes
	}{
		{"parent_read", "parent_alias"},
		{"slice_send", "send_reference"},
		{"global_store", "store_escape"},
		{"cached_singleton", "store_escape"},
		{"loop_alloc", "loop"},
	}
	for _, tc := range cases {
		t.Run(tc.fixture, func(t *testing.T) {
			s := makeSliceSite(t, analyseFixture(t, tc.fixture))
			if s.Decision != lifetime.DecisionUnknown {
				t.Fatalf("%s: decision=%s, want unknown (release=%+v)", tc.fixture, s.Decision, s.Release)
			}
			if !strings.Contains(reasonCodes(s), tc.want) {
				t.Fatalf("%s: reasons %q do not contain %q (all: %+v)", tc.fixture, reasonCodes(s), tc.want, s.Reasons)
			}
			if s.EscapePath == "" && len(s.Path) == 0 {
				t.Fatalf("%s: unknown site must carry a witness path", tc.fixture)
			}
		})
	}
}

func TestDemoCandidate(t *testing.T) {
	dir := filepath.Join(repoRoot(t), "cmd", "demo")
	prog, err := load.Load(load.Options{Dir: dir, Patterns: []string{"."}})
	if err != nil {
		t.Fatal(err)
	}
	rep := lifetime.Analyse(prog, "test")
	s := makeSliceSite(t, rep)
	if s.Decision != lifetime.DecisionCandidate {
		t.Fatalf("demo: decision=%s reasons=%s", s.Decision, reasonCodes(s))
	}
}
