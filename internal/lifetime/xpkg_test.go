package lifetime_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/lifetime"
	"github.com/anicoll/alloy/internal/load"
)

func analyseXpkg(t *testing.T, app string, scope load.Scope) *lifetime.Report {
	t.Helper()
	dir := filepath.Join(repoRoot(t), "testdata", "xpkg", app)
	prog, err := load.Load(load.Options{Dir: dir, Patterns: []string{"."}, Dependencies: true})
	if err != nil {
		t.Fatal(err)
	}
	prog.Scope = scope
	return lifetime.Analyse(prog, "test")
}

func storageSite(t *testing.T, rep *lifetime.Report) lifetime.SiteReport {
	t.Helper()
	for _, s := range rep.Sites {
		if strings.HasPrefix(s.Function, "example.com/storage.Build") {
			return s
		}
	}
	t.Fatalf("no site in storage.Build; sites: %+v", rep.Sites)
	return lifetime.SiteReport{}
}

func hasReason(s lifetime.SiteReport, code string) bool {
	for _, r := range s.Reasons {
		if r.Code == code {
			return true
		}
	}
	return false
}

// Paired fixtures: the same fresh allocation in a dependency flows into a
// callee in another dependency. Only the callee differs.
func TestCrossPackageLifetimePairedFixtures(t *testing.T) {
	dep := load.Scope{Mode: load.ScopeDependencies}

	borrow := storageSite(t, analyseXpkg(t, "app_borrow", dep))
	path := strings.Join(borrow.Path, " | ")
	if !strings.Contains(path, "example.com/storage.Build") || !strings.Contains(path, "example.com/app_borrow.process") {
		t.Errorf("borrow path does not cross the package boundary: %s", path)
	}
	if hasReason(borrow, "store_escape") || borrow.ProcessLifetimeRoot {
		t.Errorf("a read-only callee must not publish the allocation: %+v", borrow.Reasons)
	}

	publish := storageSite(t, analyseXpkg(t, "app_publish", dep))
	if !hasReason(publish, "store_escape") {
		t.Errorf("publishing callee in another package not detected: %+v", publish.Reasons)
	}
	if publish.Decision == lifetime.DecisionCandidate {
		t.Errorf("an allocation published by a dependency was accepted as a candidate")
	}

	// Without dependency scope the callee body is not modelled, so the
	// analysis must not conclude anything it cannot see.
	opaque := analyseXpkg(t, "app_borrow", load.Scope{})
	for _, s := range opaque.Sites {
		if s.Decision == lifetime.DecisionCandidate {
			t.Errorf("candidate decided with dependency bodies out of scope: %+v", s)
		}
	}
}
