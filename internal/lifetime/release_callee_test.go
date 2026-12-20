package lifetime_test

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/lifetime"
)

// lineOf returns the 1-based line of the first line of file containing sub.
func lineOf(t *testing.T, file, sub string) int {
	t.Helper()
	src, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	for i, l := range strings.Split(string(src), "\n") {
		if strings.Contains(l, sub) {
			return i + 1
		}
	}
	t.Fatalf("%s: no line containing %q", file, sub)
	return 0
}

func posLine(pos string) int {
	parts := strings.Split(pos, ":")
	if len(parts) < 2 {
		return -1
	}
	n, err := strconv.Atoi(parts[len(parts)-2])
	if err != nil {
		return -1
	}
	return n
}

// TestReleaseNotBeforeSynchronousCalleeRead pins OWN-001 / CF-002 /
// DIFF-001 / CC-003: a synchronous callee's reads are accesses of the
// tracked storage, so a candidate release may not precede the call that
// makes them. Each fixture allocates in fn, then a callee (named or
// reached through a goroutine chain, or an unbound literal) reads it at
// the line holding callText. The site must either decline or release at
// or after that line.
func TestReleaseNotBeforeSynchronousCalleeRead(t *testing.T) {
	cases := []struct {
		fixture  string
		fn       string // suffix of the allocating function
		callText string // line the read happens on
		// sameLine: the allocation and the read share a line, so line order
		// cannot tell them apart; require the release to be the call itself.
		sameLine bool
	}{
		{"own001_sync_callee", "f", "use(b)", false},
		{"own001_goroutine_chain", "launch", "out <- helper(b)", false},
		{"own001_slice_literal", "main", "read([][]byte", true},
		{"diff001_ambiguous_10", "unit1", "read(v1)", false},
		{"diff001_concurrent_135", "unit1", "read(b)", false},
		{"diff001_concurrent_172", "unit1", "read(b)", false},
		{"diff001_simple_116", "unit1", "pass(b)", false},
		{"diff001_simple_14", "unit3", "pass(b)", false},
		{"diff001_simple_19", "unit3", "read(b)", false},
		{"diff001_simple_4", "unit1", "pass(b)", false},
	}
	for _, c := range cases {
		t.Run(c.fixture, func(t *testing.T) {
			rep := analyseFixture(t, c.fixture)
			file := filepath.Join(repoRoot(t), "testdata", c.fixture, "main.go")
			// goroutine_chain: the read is in consume, not the allocator.
			callLine := lineOf(t, file, c.callText)
			found := false
			for _, s := range rep.Sites {
				if !strings.HasSuffix(s.Function, "."+c.fn) {
					continue
				}
				found = true
				if s.Decision != lifetime.DecisionCandidate {
					continue
				}
				if s.Release == nil {
					t.Errorf("%s: candidate without release", s.Position)
					continue
				}
				if c.sameLine && s.Release.Kind != "call_use" {
					t.Errorf("%s: candidate released after %s at %s, not after the reading call", s.Position, s.Release.Kind, s.Release.Position)
				}
				if l := posLine(s.Release.Position); l < callLine {
					t.Errorf("%s: candidate released after %s at %s (line %d) before the callee read at line %d (%s)",
						s.Position, s.Release.Kind, s.Release.Position, l, callLine, c.callText)
				}
			}
			if !found {
				t.Fatalf("no site in %s", c.fn)
			}
		})
	}
}

// TestReleaseAfterLaterWriteStillCandidate is the control: use(b); b[1]=2
// keeps its candidate release after the later write.
func TestReleaseAfterLaterWriteStillCandidate(t *testing.T) {
	rep := analyseFixture(t, "own001_sync_callee")
	file := filepath.Join(repoRoot(t), "testdata", "own001_sync_callee", "main.go")
	writeLine := lineOf(t, file, "b[1] = 2")
	s := siteByFuncSuffix(t, rep, ".g")
	if s.Decision != lifetime.DecisionCandidate || s.Release == nil {
		t.Fatalf("g: decision=%s reasons=%s, want candidate", s.Decision, reasonCodes(s))
	}
	if l := posLine(s.Release.Position); l < writeLine {
		t.Fatalf("g: release at line %d, before the write at line %d", l, writeLine)
	}
}

// TestDeferredUseBlocksCandidate kills the #92 MUT-001 mutant that drops
// the deferred_use blocker: a deferred call reads the storage at return,
// after the last direct access, so the site must stay unknown with the
// named blocker and no release point.
func TestDeferredUseBlocksCandidate(t *testing.T) {
	s := siteByFuncSuffix(t, analyseFixture(t, "mut001_defer_read"), ".f")
	if s.Decision != lifetime.DecisionUnknown || s.Release != nil {
		t.Fatalf("decision=%s release=%+v, want unknown with no release", s.Decision, s.Release)
	}
	found := false
	for _, r := range s.Reasons {
		if r.Code == "deferred_use" {
			found = true
		}
	}
	if !found {
		t.Fatalf("reasons=%s, want deferred_use", reasonCodes(s))
	}
}
