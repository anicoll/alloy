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
		{"global_store", "store_escape"},
		{"cached_singleton", "store_escape"},
		{"loop_alloc", "loop"},
		{"library_unknown_caller", "returned_to_unknown_caller"},
		{"map_store", "store_to_map"},
		{"panic_value", "panic_escape"},
		{"mutex_publication", "store_escape"},
		{"worker_pool", "channel_reference_transfer"},
		{"return_field", "store_escape"},
		{"waitgroup_no_add", "parent_alias"},
		{"linked_list_global", "store_escape"},
		{"subslice_closure", "parent_alias"},
		{"waitgroup_early_done", "parent_alias"},
		{"waitgroup_grandchild", "parent_alias"},
		{"channel_buffered", "channel_reference_transfer"},
		{"select_send", "select_participation"},
		{"deferred_read", "closure_capture_escape"},
		{"append_escape", "append_may_replace"},
		{"interface_send", "interface_box"},
		{"spawn_return_fork", "terminal_release_point"},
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

// slice_send is no longer a mutant once channel transfer is proved:
// the subslice crosses an unbuffered channel with a single receiver,
// so ownership (and release) moves to the receiver in main.
func TestChannelTransferCandidate(t *testing.T) {
	s := makeSliceSite(t, analyseFixture(t, "slice_send"))
	if s.Decision != lifetime.DecisionCandidate {
		t.Fatalf("slice_send: decision=%s reasons=%s conditions=%+v", s.Decision, reasonCodes(s), s.Conditions)
	}
	if s.Release == nil || !strings.Contains(s.Release.Function, ".main") {
		t.Fatalf("slice_send: release=%+v, want release in main (receiver)", s.Release)
	}
}

func TestWaitGroupJoinedCandidate(t *testing.T) {
	s := makeSliceSite(t, analyseFixture(t, "waitgroup_joined"))
	if s.Decision != lifetime.DecisionCandidate {
		t.Fatalf("waitgroup_joined: decision=%s reasons=%s conditions=%+v", s.Decision, reasonCodes(s), s.Conditions)
	}
	if s.Release == nil || !strings.Contains(s.Release.Function, "launchJoined") {
		t.Fatalf("waitgroup_joined: release=%+v, want release in launchJoined (parent, after Wait)", s.Release)
	}
}

func TestGrandchildChainCandidate(t *testing.T) {
	s := makeSliceSite(t, analyseFixture(t, "grandchild_chain"))
	if s.Decision != lifetime.DecisionCandidate {
		t.Fatalf("grandchild_chain: decision=%s reasons=%s", s.Decision, reasonCodes(s))
	}
	if s.Release == nil || !strings.Contains(s.Release.Function, "grand") {
		t.Fatalf("grandchild_chain: release=%+v, want release in grand", s.Release)
	}
}

func TestWaitGroupDeferredDoneCandidate(t *testing.T) {
	s := makeSliceSite(t, analyseFixture(t, "waitgroup_deferred_done"))
	if s.Decision != lifetime.DecisionCandidate {
		t.Fatalf("waitgroup_deferred_done: decision=%s reasons=%s conditions=%+v", s.Decision, reasonCodes(s), s.Conditions)
	}
}

func TestRecursivePassthroughCandidate(t *testing.T) {
	s := makeSliceSite(t, analyseFixture(t, "recursive_passthrough"))
	if s.Decision != lifetime.DecisionCandidate {
		t.Fatalf("recursive_passthrough: decision=%s reasons=%s", s.Decision, reasonCodes(s))
	}
	if s.Release == nil || !strings.Contains(s.Release.Function, "consume") {
		t.Fatalf("recursive_passthrough: release=%+v, want release in consume", s.Release)
	}
}

func TestLinkedListRegionCandidate(t *testing.T) {
	rep := analyseFixture(t, "linked_list_region")
	s := siteByFuncSuffix(t, rep, ".buildList")
	if s.Decision != lifetime.DecisionRegionCandidate {
		t.Fatalf("linked_list_region: decision=%s reasons=%s conditions=%+v", s.Decision, reasonCodes(s), s.Conditions)
	}
	if s.Release != nil {
		t.Fatalf("linked_list_region: region candidate must not emit a release point, got %+v", s.Release)
	}
	pending := strings.Join(s.PendingChecks, " ")
	if !strings.Contains(pending, "traversal_termination") {
		t.Fatalf("linked_list_region: pending=%q, want traversal_termination", pending)
	}
}

func TestBranchTwoExitsCandidate(t *testing.T) {
	s := makeSliceSite(t, analyseFixture(t, "branch_two_exits"))
	if s.Decision != lifetime.DecisionCandidate {
		t.Fatalf("branch_two_exits: decision=%s reasons=%s conditions=%+v", s.Decision, reasonCodes(s), s.Conditions)
	}
	if len(s.Releases) < 2 {
		t.Fatalf("branch_two_exits: releases=%+v, want at least 2 (one per exit)", s.Releases)
	}
	for _, r := range s.Releases {
		if !strings.Contains(r.Function, "consume") {
			t.Fatalf("branch_two_exits: release in %s, want consume", r.Function)
		}
	}
}

func siteByFuncSuffix(t *testing.T, rep *lifetime.Report, suffix string) lifetime.SiteReport {
	t.Helper()
	for _, s := range rep.Sites {
		if strings.HasSuffix(s.Function, suffix) {
			return s
		}
	}
	t.Fatalf("no site in func suffix %q (sites: %+v)", suffix, rep.Sites)
	return lifetime.SiteReport{}
}

func TestDemoPatterns(t *testing.T) {
	dir := filepath.Join(repoRoot(t), "cmd", "demo")
	prog, err := load.Load(load.Options{Dir: dir, Patterns: []string{"."}})
	if err != nil {
		t.Fatal(err)
	}
	rep := lifetime.Analyse(prog, "test")

	// Canonical build feeds several patterns (spawn, closure, generic
	// pass-through, method, multi-load); every transfer path must
	// terminate in a release after its last access.
	build := siteByFuncSuffix(t, rep, ".build")
	if build.Decision != lifetime.DecisionCandidate {
		t.Fatalf("demo build: %s (%s)", build.Decision, reasonCodes(build))
	}
	releaseFuncs := ""
	for _, r := range build.Releases {
		releaseFuncs += r.Function + ";"
	}
	for _, want := range []string{"consume", "run", "sumConsume", "launchJoined", "channelPattern"} {
		if !strings.Contains(releaseFuncs, want) {
			t.Fatalf("demo build: releases in %q, want a release in %s", releaseFuncs, want)
		}
	}

	// Generics: the instantiated buildG[byte] site, not the origin.
	gen := siteByFuncSuffix(t, rep, "buildG[byte]")
	if gen.Decision != lifetime.DecisionCandidate {
		t.Fatalf("demo buildG[byte]: %s (%s)", gen.Decision, reasonCodes(gen))
	}
	if siteByFuncSuffix(t, rep, ".pair").Decision != lifetime.DecisionCandidate {
		t.Fatalf("demo pair (tuple return): want candidate")
	}
	// The deliberate escape stays unknown with a store witness.
	esc := siteByFuncSuffix(t, rep, ".launchEscaped")
	if esc.Decision != lifetime.DecisionUnknown || !strings.Contains(reasonCodes(esc), "store_escape") {
		t.Fatalf("demo launchEscaped: decision=%s reasons=%s, want unknown/store_escape", esc.Decision, reasonCodes(esc))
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
