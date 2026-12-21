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
	// The analyser's release is in the spawned closure (launch$1), after
	// its load — not the model's scope-end release in build. The model
	// consumes that plan (#117 B3); it still cannot check it because the
	// closure's channel identity is unsupported in the release function,
	// so the site fails closed as model_unsupported with the candidate
	// preserved.
	if !strings.Contains(s.Release.Function, "launch$1") {
		t.Fatalf("closure_spawn: release=%+v, want release in the spawned closure (launch$1)", s.Release)
	}
	if s.Verification != lifetime.VerificationModelUnsupported {
		t.Fatalf("closure_spawn: verification=%q (%q), want model_unsupported", s.Verification, s.VerificationDetail)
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

// TestWaitGroupCounterexample pins the issue #9 §1 counterexample: an
// earlier-path Done makes the join proof fail, so the site is unknown.
// The diagnostic must name the completion signal (the Done on the early
// path) and the potentially surviving access (the read that can follow
// it once Wait returns early).
func TestWaitGroupCounterexampleUnknown(t *testing.T) {
	rep := analyseFixture(t, "waitgroup_counter")
	s := siteByFuncSuffix(t, rep, ".launch")
	if s.Decision != lifetime.DecisionUnknown {
		t.Fatalf("waitgroup_counter: decision=%s reasons=%s, want unknown", s.Decision, reasonCodes(s))
	}
	// The failing proof must point at the completion signal and at the
	// access that can survive it, not merely at "something went wrong".
	found := false
	for _, c := range s.Conditions {
		if c.OK || c.Code != "terminal_release_point" {
			continue
		}
		d := c.Detail
		if !strings.Contains(d, "join proof failed") {
			continue
		}
		if !strings.Contains(d, "completion signal") ||
			!strings.Contains(d, "(*sync.WaitGroup).Done") ||
			!strings.Contains(d, "can be followed by a tracked access") ||
			!strings.Contains(d, "load_scalar") {
			t.Fatalf("waitgroup_counter: diagnostic must name the Done and the surviving access, got %q", d)
		}
		found = true
	}
	if !found {
		t.Fatalf("waitgroup_counter: no failing terminal_release_point naming the completion signal; conditions=%+v", s.Conditions)
	}
	if s.Release != nil {
		t.Fatalf("waitgroup_counter: unknown site must not emit a release point, got %+v", s.Release)
	}
}

// TestWaitGroupConditionalWaitUnknown pins the conditional-Wait shape: on
// the !flag path the parent reads without waiting, so Wait does not dominate
// every parent access and the join proof must fail (unknown).
func TestWaitGroupConditionalWaitUnknown(t *testing.T) {
	rep := analyseFixture(t, "waitgroup_conditional_wait")
	s := siteByFuncSuffix(t, rep, ".launch")
	if s.Decision != lifetime.DecisionUnknown {
		t.Fatalf("waitgroup_conditional_wait: decision=%s reasons=%s, want unknown", s.Decision, reasonCodes(s))
	}
	// A multi-block joining parent is not modelled in v1: the checker must
	// fail closed rather than guess which access the Wait dominates.
	found := false
	for _, c := range s.Conditions {
		if c.OK || c.Code != "terminal_release_point" {
			continue
		}
		d := c.Detail
		if !strings.Contains(d, "join release points are not modelled") {
			continue
		}
		found = true
	}
	if !found {
		t.Fatalf("waitgroup_conditional_wait: no failing terminal_release_point; conditions=%+v", s.Conditions)
	}
	if s.Release != nil {
		t.Fatalf("waitgroup_conditional_wait: unknown site must not emit a release point, got %+v", s.Release)
	}
}

// TestWaitGroupUnrelatedDoneUnknown pins the unrelated-signalling shape: an
// unrelated goroutine signals Done on the same group, so its Done can fire
// before the child reads and Wait can return while the child still accesses
// the storage. The join proof must fail (unknown).
func TestWaitGroupUnrelatedDoneUnknown(t *testing.T) {
	rep := analyseFixture(t, "waitgroup_unrelated_done")
	s := siteByFuncSuffix(t, rep, ".launch")
	if s.Decision != lifetime.DecisionUnknown {
		t.Fatalf("waitgroup_unrelated_done: decision=%s reasons=%s, want unknown", s.Decision, reasonCodes(s))
	}
	// The diagnostic must name the completion signal (the Done on the
	// unrelated value) and the fact that its identity is not confined to the
	// joined group, not merely "something went wrong".
	found := false
	for _, c := range s.Conditions {
		if c.OK || c.Code != "terminal_release_point" {
			continue
		}
		d := c.Detail
		if !strings.Contains(d, "join proof failed") {
			continue
		}
		if !strings.Contains(d, "identity is not confined") ||
			!strings.Contains(d, "a Done on a value other than the joined group") {
			t.Fatalf("waitgroup_unrelated_done: diagnostic must name the unrelated Done, got %q", d)
		}
		found = true
	}
	if !found {
		t.Fatalf("waitgroup_unrelated_done: no failing terminal_release_point; conditions=%+v", s.Conditions)
	}
	if s.Release != nil {
		t.Fatalf("waitgroup_unrelated_done: unknown site must not emit a release point, got %+v", s.Release)
	}
}

// TestWaitGroupMutexDonesUnknown pins the mutually-exclusive-Done shape: two
// Done instructions on different branches, one of which fires before the
// read. The join proof must check every Done's reachable aftermath, not just
// the first clean-looking one, so the site is unknown.
func TestWaitGroupMutexDonesUnknown(t *testing.T) {
	rep := analyseFixture(t, "waitgroup_mutex_dones")
	s := siteByFuncSuffix(t, rep, ".launch")
	if s.Decision != lifetime.DecisionUnknown {
		t.Fatalf("waitgroup_mutex_dones: decision=%s reasons=%s, want unknown", s.Decision, reasonCodes(s))
	}
	found := false
	for _, c := range s.Conditions {
		if c.OK || c.Code != "terminal_release_point" {
			continue
		}
		d := c.Detail
		if !strings.Contains(d, "join proof failed") {
			continue
		}
		// The diagnostic must name the completion signal and the access that
		// can survive it, not merely "something went wrong".
		if !strings.Contains(d, "completion signal") ||
			!strings.Contains(d, "(*sync.WaitGroup).Done") ||
			!strings.Contains(d, "can be followed by a tracked access") ||
			!strings.Contains(d, "load_scalar") {
			t.Fatalf("waitgroup_mutex_dones: diagnostic must name the Done and the surviving access, got %q", d)
		}
		found = true
	}
	if !found {
		t.Fatalf("waitgroup_mutex_dones: no failing terminal_release_point; conditions=%+v", s.Conditions)
	}
	if s.Release != nil {
		t.Fatalf("waitgroup_mutex_dones: unknown site must not emit a release point, got %+v", s.Release)
	}
}

// TestWaitGroupReuseUnknown pins the WaitGroup-reuse shape: two Add calls on
// the same group (two generations). The checker cannot match the group to a
// single generation, so the join proof fails closed.
func TestWaitGroupReuseUnknown(t *testing.T) {
	rep := analyseFixture(t, "waitgroup_reuse")
	s := siteByFuncSuffix(t, rep, ".launch")
	if s.Decision != lifetime.DecisionUnknown {
		t.Fatalf("waitgroup_reuse: decision=%s reasons=%s, want unknown", s.Decision, reasonCodes(s))
	}
	found := false
	for _, c := range s.Conditions {
		if c.OK || c.Code != "terminal_release_point" {
			continue
		}
		d := c.Detail
		if !strings.Contains(d, "join proof failed") {
			continue
		}
		if !strings.Contains(d, "reuse across generations") {
			t.Fatalf("waitgroup_reuse: diagnostic must name the reuse, got %q", d)
		}
		found = true
	}
	if !found {
		t.Fatalf("waitgroup_reuse: no failing terminal_release_point; conditions=%+v", s.Conditions)
	}
	if s.Release != nil {
		t.Fatalf("waitgroup_reuse: unknown site must not emit a release point, got %+v", s.Release)
	}
}

// TestWaitGroupVariableDeltaUnknown pins the variable-delta shape: the Add
// delta is a variable, not a constant 1. The checker cannot reason about the
// counter's value across the join, so the join proof fails closed.
func TestWaitGroupVariableDeltaUnknown(t *testing.T) {
	rep := analyseFixture(t, "waitgroup_variable_delta")
	s := siteByFuncSuffix(t, rep, ".launch")
	if s.Decision != lifetime.DecisionUnknown {
		t.Fatalf("waitgroup_variable_delta: decision=%s reasons=%s, want unknown", s.Decision, reasonCodes(s))
	}
	found := false
	for _, c := range s.Conditions {
		if c.OK || c.Code != "terminal_release_point" {
			continue
		}
		d := c.Detail
		if !strings.Contains(d, "join proof failed") {
			continue
		}
		if !strings.Contains(d, "variable deltas are not modelled") {
			t.Fatalf("waitgroup_variable_delta: diagnostic must name the variable delta, got %q", d)
		}
		found = true
	}
	if !found {
		t.Fatalf("waitgroup_variable_delta: no failing terminal_release_point; conditions=%+v", s.Conditions)
	}
	if s.Release != nil {
		t.Fatalf("waitgroup_variable_delta: unknown site must not emit a release point, got %+v", s.Release)
	}
}

// TestWaitGroupAliasDoneUnknown pins the aliased-value shape: a Done is
// signalled on a WaitGroup value other than the one joined at the spawn (a
// helper's parameter aliasing the group). The checker cannot prove the alias
// denotes the same group, so the identity proof fails closed.
func TestWaitGroupAliasDoneUnknown(t *testing.T) {
	rep := analyseFixture(t, "waitgroup_alias")
	s := siteByFuncSuffix(t, rep, ".launch")
	if s.Decision != lifetime.DecisionUnknown {
		t.Fatalf("waitgroup_alias: decision=%s reasons=%s, want unknown", s.Decision, reasonCodes(s))
	}
	found := false
	for _, c := range s.Conditions {
		if c.OK || c.Code != "terminal_release_point" {
			continue
		}
		d := c.Detail
		if !strings.Contains(d, "join proof failed") {
			continue
		}
		// The diagnostic must name the completion signal on the non-joined
		// value, not merely "something went wrong".
		if !strings.Contains(d, "identity is not confined") ||
			!strings.Contains(d, "a Done on a value other than the joined group") {
			t.Fatalf("waitgroup_alias: diagnostic must name the aliased Done, got %q", d)
		}
		found = true
	}
	if !found {
		t.Fatalf("waitgroup_alias: no failing terminal_release_point; conditions=%+v", s.Conditions)
	}
	if s.Release != nil {
		t.Fatalf("waitgroup_alias: unknown site must not emit a release point, got %+v", s.Release)
	}
}

// TestWaitGroupDeferredAccessUnknown pins the deferred-access shape: the child
// defers the read itself, so the access runs on the deferred path after the
// completion signal. The defer-stack order is not modelled, so the join proof
// fails closed.
func TestWaitGroupDeferredAccessUnknown(t *testing.T) {
	rep := analyseFixture(t, "waitgroup_deferred_access")
	s := siteByFuncSuffix(t, rep, ".launch")
	if s.Decision != lifetime.DecisionUnknown {
		t.Fatalf("waitgroup_deferred_access: decision=%s reasons=%s, want unknown", s.Decision, reasonCodes(s))
	}
	found := false
	for _, c := range s.Conditions {
		if c.OK || c.Code != "terminal_release_point" {
			continue
		}
		d := c.Detail
		if !strings.Contains(d, "join proof failed") {
			continue
		}
		// The diagnostic must name the deferred call and the fact that the
		// defer-stack order is not modelled, not merely "something went
		// wrong".
		if !strings.Contains(d, "defers a call other than the completion signal") ||
			!strings.Contains(d, "defer-stack order is not modelled") {
			t.Fatalf("waitgroup_deferred_access: diagnostic must name the deferred access, got %q", d)
		}
		found = true
	}
	if !found {
		t.Fatalf("waitgroup_deferred_access: no failing terminal_release_point; conditions=%+v", s.Conditions)
	}
	if s.Release != nil {
		t.Fatalf("waitgroup_deferred_access: unknown site must not emit a release point, got %+v", s.Release)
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

// TestRegionPropertiesDistinguishSafeAndBoundedRetention pins issue #9
// §3: a closed local cohort proves safe retention and ownership
// closure, but not bounded retention or reclamation progress.
func TestRegionPropertiesDistinguishSafeAndBoundedRetention(t *testing.T) {
	s := siteByFuncSuffix(t, analyseFixture(t, "linked_list_region"), ".buildList")
	if s.Properties.LifetimeSafety != lifetime.PropertyProven {
		t.Errorf("region: lifetime_safety=%q, want proven (safe retention)", s.Properties.LifetimeSafety)
	}
	if s.Properties.OwnershipClosure != lifetime.PropertyProven {
		t.Errorf("region: ownership_closure=%q, want proven", s.Properties.OwnershipClosure)
	}
	if s.Properties.BoundedRetention != lifetime.PropertyUnknown {
		t.Errorf("region: bounded_retention=%q, want unknown", s.Properties.BoundedRetention)
	}
	if s.Properties.ReclamationProgress != lifetime.PropertyUnknown {
		t.Errorf("region: reclamation_progress=%q, want unknown", s.Properties.ReclamationProgress)
	}
	if s.ProcessLifetimeRoot {
		t.Errorf("region: process_lifetime_root=true (%q), want a local root", s.RetentionRoot)
	}
}

// TestCyclicGraphLocalRemainsRegionCandidate pins the bounded-local
// cyclic graph fixture and the guard that region candidates never
// become release candidates without the pending evidence.
func TestCyclicGraphLocalRemainsRegionCandidate(t *testing.T) {
	s := siteByFuncSuffix(t, analyseFixture(t, "cyclic_graph_local"), ".buildCycle")
	if s.Decision != lifetime.DecisionRegionCandidate {
		t.Fatalf("cyclic_graph_local: decision=%s reasons=%s conditions=%+v", s.Decision, reasonCodes(s), s.Conditions)
	}
	if s.Release != nil || len(s.Releases) != 0 {
		t.Fatalf("cyclic_graph_local: region candidate must not emit release points, got release=%+v releases=%+v", s.Release, s.Releases)
	}
	if s.Properties.BoundedRetention != lifetime.PropertyUnknown || s.Properties.ReclamationProgress != lifetime.PropertyUnknown {
		t.Fatalf("cyclic_graph_local: properties=%+v, want bounded retention and reclamation progress unknown", s.Properties)
	}
}

// TestCyclicGraphGlobalIsProcessLifetimeUnknown pins the external
// cyclic graph: publishing through a package-level root defeats the
// region proof and identifies that root.
func TestCyclicGraphGlobalIsProcessLifetimeUnknown(t *testing.T) {
	s := siteByFuncSuffix(t, analyseFixture(t, "cyclic_graph_global"), ".buildCycle")
	if s.Decision != lifetime.DecisionUnknown {
		t.Fatalf("cyclic_graph_global: decision=%s, want unknown", s.Decision)
	}
	if !s.ProcessLifetimeRoot || !strings.Contains(s.RetentionRoot, "globalCycleRoot") {
		t.Fatalf("cyclic_graph_global: retention root=%q process=%v, want globalCycleRoot process root", s.RetentionRoot, s.ProcessLifetimeRoot)
	}
	if s.Release != nil {
		t.Fatalf("cyclic_graph_global: unknown site must not emit a release, got %+v", s.Release)
	}
}

// TestLongLivedCacheProcessRoot pins process-lifetime identification
// for allocations retained by a package-level cache.
func TestLongLivedCacheProcessRoot(t *testing.T) {
	s := siteByFuncSuffix(t, analyseFixture(t, "long_lived_cache"), ".put")
	if s.Decision != lifetime.DecisionUnknown {
		t.Fatalf("long_lived_cache: decision=%s, want unknown", s.Decision)
	}
	if !strings.Contains(reasonCodes(s), "store_to_map") {
		t.Fatalf("long_lived_cache: reasons=%q, want store_to_map", reasonCodes(s))
	}
	if !s.ProcessLifetimeRoot || !strings.Contains(s.RetentionRoot, "cache") {
		t.Fatalf("long_lived_cache: retention root=%q process=%v, want package-level cache", s.RetentionRoot, s.ProcessLifetimeRoot)
	}
	if s.Properties.BoundedRetention != lifetime.PropertyUnknown || s.Properties.ReclamationProgress != lifetime.PropertyUnknown {
		t.Fatalf("long_lived_cache: properties=%+v, want retention/reclamation unknown", s.Properties)
	}
}

// TestLongLivedCollectionProcessRoot pins process-lifetime
// identification for a package-level collection of retained values.
func TestLongLivedCollectionProcessRoot(t *testing.T) {
	s := siteByFuncSuffix(t, analyseFixture(t, "long_lived_collection"), ".retain")
	if s.Decision != lifetime.DecisionUnknown {
		t.Fatalf("long_lived_collection: decision=%s, want unknown", s.Decision)
	}
	if !strings.Contains(reasonCodes(s), "store_escape") {
		t.Fatalf("long_lived_collection: reasons=%q, want store_escape", reasonCodes(s))
	}
	if !s.ProcessLifetimeRoot || !strings.Contains(s.RetentionRoot, "retained") {
		t.Fatalf("long_lived_collection: retention root=%q process=%v, want package-level retained", s.RetentionRoot, s.ProcessLifetimeRoot)
	}
}

// TestStrategyTaxonomyPreserved pins issue #9 §7: deterministic,
// region and tracing-GC fallback outcomes are reported as distinct
// strategies and are never relabelled as one another.
func TestStrategyTaxonomyPreserved(t *testing.T) {
	cand := makeSliceSite(t, analyseFixture(t, "target_transfer"))
	if cand.Strategy != lifetime.StrategyDeterministicCandidate {
		t.Fatalf("candidate strategy=%q, want %q", cand.Strategy, lifetime.StrategyDeterministicCandidate)
	}
	region := siteByFuncSuffix(t, analyseFixture(t, "cyclic_graph_local"), ".buildCycle")
	if region.Strategy != lifetime.StrategyRegionCandidate {
		t.Fatalf("region strategy=%q, want %q", region.Strategy, lifetime.StrategyRegionCandidate)
	}
	unknown := makeSliceSite(t, analyseFixture(t, "global_store"))
	if unknown.Strategy != lifetime.StrategyTracingGC {
		t.Fatalf("unknown strategy=%q, want %q", unknown.Strategy, lifetime.StrategyTracingGC)
	}
}

// TestModelCheckSoundMarksSiteChecked pins §2 integration: when the
// independent bounded checker is sound and complete, the site is matched to
// a modelled allocation, and the analyser's release point is the scope end
// the model evaluates, the site is model_checked.
func TestModelCheckSoundMarksSiteChecked(t *testing.T) {
	rep := analyseFixture(t, "model_checked_scope_end")
	if rep.ModelCheck == nil || !rep.ModelCheck.Sound || !rep.ModelCheck.Complete {
		t.Fatalf("model_checked_scope_end: model_check=%+v, want sound and complete", rep.ModelCheck)
	}
	s := siteByFuncSuffix(t, rep, ".main")
	if s.Decision != lifetime.DecisionCandidate {
		t.Fatalf("model_checked_scope_end: decision=%s reasons=%s, want candidate", s.Decision, reasonCodes(s))
	}
	if s.Verification != lifetime.VerificationModelChecked {
		t.Fatalf("model_checked_scope_end: verification=%q (%q), want model_checked", s.Verification, s.VerificationDetail)
	}
}

// TestModelCheckedForAnalyserReleasePoint pins #117 B3/VER-001: the model
// consumes SiteReport.Releases, so a candidate whose release point is
// elsewhere (in launch, not in build; and after a call in main, not at
// scope end) is model_checked only when the analyser's own plan was
// applied and found sound.
func TestModelCheckedForAnalyserReleasePoint(t *testing.T) {
	for _, c := range []struct{ fixture, fn, wantReleaseFn string }{
		{"model_checked_join", ".build", "launch"},
		{"ver001_scope_end", ".main", ".main"},
	} {
		t.Run(c.fixture, func(t *testing.T) {
			rep := analyseFixture(t, c.fixture)
			if rep.ModelCheck == nil || !rep.ModelCheck.Sound || !rep.ModelCheck.Complete {
				t.Fatalf("model_check=%+v, want sound and complete", rep.ModelCheck)
			}
			s := siteByFuncSuffix(t, rep, c.fn)
			if s.Decision != lifetime.DecisionCandidate {
				t.Fatalf("decision=%s reasons=%s, want candidate", s.Decision, reasonCodes(s))
			}
			if s.Release == nil || !strings.Contains(s.Release.Function, c.wantReleaseFn) {
				t.Fatalf("release=%+v, want release in %s (the analyser's plan, not scope end)", s.Release, c.wantReleaseFn)
			}
			if s.Verification != lifetime.VerificationModelChecked {
				t.Fatalf("verification=%q (%q), want model_checked for the analyser's release plan", s.Verification, s.VerificationDetail)
			}
			if !strings.Contains(s.VerificationDetail, "analyser's release plan") {
				t.Fatalf("verification detail=%q, want it to name the analyser's release plan", s.VerificationDetail)
			}
		})
	}
}

// TestModelCheckConsumesCalleeReleasePlan pins #117 B3: the analyser
// proposes the release in the spawned callee (consume), not at the
// allocating function's scope end. The model applies that plan and
// checks it, instead of downgrading the candidate on its own racing
// scope-end proposal.
func TestModelCheckConsumesCalleeReleasePlan(t *testing.T) {
	rep := analyseFixture(t, "model_violation_local_spawn")
	if rep.ModelCheck == nil || !rep.ModelCheck.Sound || !rep.ModelCheck.Complete {
		t.Fatalf("model_violation_local_spawn: model_check=%+v, want sound and complete for the analyser's plan", rep.ModelCheck)
	}
	s := siteByFuncSuffix(t, rep, ".launch")
	if s.Release == nil || !strings.Contains(s.Release.Function, ".consume") {
		t.Fatalf("model_violation_local_spawn: release=%+v, want release in consume", s.Release)
	}
	if s.Decision != lifetime.DecisionCandidate {
		t.Fatalf("model_violation_local_spawn: decision=%s reasons=%s, want candidate", s.Decision, reasonCodes(s))
	}
	if s.Verification != lifetime.VerificationModelChecked {
		t.Fatalf("model_violation_local_spawn: verification=%q (%q), want model_checked", s.Verification, s.VerificationDetail)
	}
}

// TestModelCheckUnsupportedFailsClosed pins that unsupported frontend
// constructs never mark a site checked, while leaving the inference
// candidate itself intact (unsupported != violated).
func TestModelCheckUnsupportedFailsClosed(t *testing.T) {
	rep := analyseFixture(t, "target_transfer")
	if rep.ModelCheck == nil {
		t.Fatal("target_transfer: expected model_check report")
	}
	if rep.ModelCheck.Sound {
		t.Fatal("target_transfer: model_check must fail closed on unsupported constructs")
	}
	s := makeSliceSite(t, rep)
	if s.Decision != lifetime.DecisionCandidate {
		t.Fatalf("target_transfer: decision=%s, want candidate preserved", s.Decision)
	}
	if s.Verification != lifetime.VerificationModelUnsupported {
		t.Fatalf("target_transfer: verification=%q, want model_unsupported", s.Verification)
	}
}

// TestCandidatePropertiesProven pins that a modelled unique-owner
// candidate proves all four §3 properties on its modelled paths
// (subject to its separately listed pending checks).
func TestCandidatePropertiesProven(t *testing.T) {
	s := makeSliceSite(t, analyseFixture(t, "target_transfer"))
	if s.Decision != lifetime.DecisionCandidate {
		t.Fatalf("target_transfer: decision=%s, want candidate", s.Decision)
	}
	want := lifetime.Properties{
		LifetimeSafety:      lifetime.PropertyProven,
		OwnershipClosure:    lifetime.PropertyProven,
		BoundedRetention:    lifetime.PropertyProven,
		ReclamationProgress: lifetime.PropertyProven,
	}
	if s.Properties != want {
		t.Fatalf("target_transfer: properties=%+v, want %+v", s.Properties, want)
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

// TestModelCheckViolationNotDiscardedByUnrelatedUnsupported pins #92
// CC-011 / #117 AC 2: a violation localised to a site is applied even
// when an unrelated function (main's fmt.Println) is unsupported.
func TestModelCheckViolationNotDiscardedByUnrelatedUnsupported(t *testing.T) {
	rep := analyseFixture(t, "model_violation_unrelated_unsupported")
	if rep.ModelCheck == nil || len(rep.ModelCheck.Unsupported) == 0 {
		t.Fatalf("model_check=%+v, want unsupported entries present (main's fmt.Println)", rep.ModelCheck)
	}
	s := siteByFuncSuffix(t, rep, ".launch")
	if s.Decision != lifetime.DecisionUnknown {
		t.Fatalf("decision=%s, want unknown (parent read after spawn)", s.Decision)
	}
	if s.Verification != lifetime.VerificationModelViolation {
		t.Fatalf("verification=%q (%q), want model_violation despite unrelated unsupported", s.Verification, s.VerificationDetail)
	}
}
