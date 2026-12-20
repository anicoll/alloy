package check_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/lifetime"
	"github.com/anicoll/alloy/internal/load"
)

func analyse(t *testing.T, fixture string) *lifetime.Report {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(filepath.Dir(filepath.Dir(wd)), "testdata", fixture)
	prog, err := load.Load(load.Options{Dir: dir, Patterns: []string{"."}})
	if err != nil {
		t.Fatal(err)
	}
	return lifetime.Analyse(prog, "test")
}

// bufSite returns the byte-buffer site of a fixture (a constant make
// lowers to an Alloc of an array).
func bufSite(t *testing.T, rep *lifetime.Report) lifetime.SiteReport {
	t.Helper()
	for _, s := range rep.Sites {
		if s.Kind == "make_slice" || strings.Contains(s.Object, "[64]byte") || strings.Contains(s.Object, "[4]byte") {
			return s
		}
	}
	t.Fatalf("no buffer site in %d sites", len(rep.Sites))
	return lifetime.SiteReport{}
}

func requireNoJoin(t *testing.T, fixture, want string) {
	t.Helper()
	s := bufSite(t, analyse(t, fixture))
	if s.Decision != lifetime.DecisionUnknown {
		t.Fatalf("%s: decision=%s, want unknown (the group join is not proven)", fixture, s.Decision)
	}
	if s.Release != nil || len(s.Releases) != 0 {
		t.Fatalf("%s: unknown site must not emit a release point, got %+v", fixture, s.Release)
	}
	found := false
	for _, c := range s.Conditions {
		if !c.OK && strings.Contains(c.Detail, want) {
			found = true
		}
	}
	if !found {
		t.Fatalf("%s: no failing condition mentions %q; conditions=%+v", fixture, want, s.Conditions)
	}
}

// CC-001: a Done issued by the parent is not the child's completion.
func TestWaitGroupParentDoneIsNotAJoin(t *testing.T) {
	requireNoJoin(t, "waitgroup_parent_done", "not executed by the spawned goroutine")
}

// CC-002: two goroutines share one group and one returns early: the early
// Done discharges the Add while the reader is still running.
func TestWaitGroupEarlyDoneOnOtherGoroutineIsNotAJoin(t *testing.T) {
	requireNoJoin(t, "waitgroup_partial_done", "go statements")
}

// A callee that signals only on some of its exit paths cannot be the join.
func TestWaitGroupDoneOnSomePathsIsNotAJoin(t *testing.T) {
	requireNoJoin(t, "waitgroup_partial_done_single", "exactly once on every exit path")
}

// Positive control: a child that signals once, on its own parameter, after
// its last access is still a proven join and still releases after Wait.
func TestWaitGroupChildDoneStillJoins(t *testing.T) {
	for _, fixture := range []string{"waitgroup_joined", "waitgroup_deferred_done"} {
		s := bufSite(t, analyse(t, fixture))
		if s.Decision != lifetime.DecisionCandidate {
			t.Fatalf("%s: decision=%s, want candidate", fixture, s.Decision)
		}
		if s.Release == nil {
			t.Fatalf("%s: candidate without a release point", fixture)
		}
	}
}
