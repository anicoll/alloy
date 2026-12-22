// Package research120 holds the permanent regression fixtures for the
// hypotheses investigated in docs/research/120/baseline.md. Tests of a
// confirmed defect assert the CORRECT behaviour and are skipped unless
// ALLOY_KNOWN_DEFECTS=1; the others pin current behaviour.
package research120

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/appendgen"
	"github.com/anicoll/alloy/internal/effects"
	"github.com/anicoll/alloy/internal/flow"
	"github.com/anicoll/alloy/internal/lifetime"
	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/reuse"
	"github.com/anicoll/alloy/internal/slotgen"
	"github.com/anicoll/alloy/internal/testexec"
)

func knownDefect(t *testing.T, finding string) {
	t.Helper()
	if os.Getenv("ALLOY_KNOWN_DEFECTS") != "1" {
		t.Skip("known defect " + finding + " (docs/research/120/baseline.md); set ALLOY_KNOWN_DEFECTS=1 to reproduce")
	}
}

func fixture(t *testing.T, name string) string {
	t.Helper()
	dir, err := filepath.Abs(filepath.Join("..", "..", "..", "testdata", "research120", name))
	if err == nil {
		dir, err = filepath.EvalSymlinks(dir)
	}
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func loadFixture(t *testing.T, name string) *load.Program {
	t.Helper()
	prog, err := load.Load(load.Options{Dir: fixture(t, name), Patterns: []string{"."}})
	if err != nil {
		t.Fatal(err)
	}
	return prog
}

func summaries(t *testing.T, name string) map[string]*effects.Summary {
	t.Helper()
	out := map[string]*effects.Summary{}
	for fn, s := range effects.ComputeAll(flow.Build(loadFixture(t, name))) {
		out[fn.Name()] = s
	}
	return out
}

func run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := testexec.Command("go", append(append([]string{"run"}, args...), ".")...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go run: %v\n%s", err, out)
	}
	return string(out)
}

// slotRun applies the slot rewrite and returns stock and rewritten output.
func slotRun(t *testing.T, name string) (stock, rewritten string) {
	t.Helper()
	prog := loadFixture(t, name)
	res, err := reuse.Transform(prog.Packages, reuse.Options{MaxRetain: reuse.DefaultMaxRetain, Slots: slotgen.Analyse(prog, "test")})
	if err != nil {
		t.Fatal(err)
	}
	dir := fixture(t, name)
	stock = run(t, dir)
	if len(res.Files) == 0 {
		return stock, stock
	}
	tmp := t.TempDir()
	replace := map[string]string{}
	for path, src := range res.Files {
		dst := filepath.Join(tmp, filepath.Base(path))
		if err := os.WriteFile(dst, src, 0o600); err != nil {
			t.Fatal(err)
		}
		replace[path] = dst
	}
	data, err := json.Marshal(map[string]any{"Replace": replace})
	if err != nil {
		t.Fatal(err)
	}
	overlay := filepath.Join(tmp, "overlay.json")
	if err := os.WriteFile(overlay, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return stock, run(t, dir, "-overlay="+overlay)
}

// F120-1 (ARCH-008, P0): -slots rewrites a store whose old value a callee
// retains through more call-result aliases than effects.traceParam follows.
func TestARCH008SlotReusePreservesRetainedValue(t *testing.T) {
	knownDefect(t, "F120-1 ARCH-008 P0")
	if stock, got := slotRun(t, "arch008_effects"); got != stock {
		t.Errorf("rewritten output %q, stock %q", got, stock)
	}
}

// F120-2 (OWN-004, P0): -slots rewrites a store whose old value is retained
// only as a pointer map key.
func TestOWN004SlotReusePreservesMapKeyTarget(t *testing.T) {
	knownDefect(t, "F120-2 OWN-004 P0")
	if stock, got := slotRun(t, "own004_slot"); got != stock {
		t.Errorf("rewritten output %q, stock %q", got, stock)
	}
}

// The loop-record path declines the same map-key hazard. This is current,
// correct behaviour.
func TestOWN004TypedReuseDeclinesMapKey(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "golife")
	if out, err := testexec.Command("go", "build", "-o", bin, "../../../cmd/golife").CombinedOutput(); err != nil {
		t.Fatalf("build golife: %v\n%s", err, out)
	}
	out, err := testexec.Command(bin, "reuse", "-typed", "-typed-escape=false", "-dir", fixture(t, "own004_typed"), ".").CombinedOutput()
	if err != nil {
		t.Fatalf("golife reuse: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "0 transformed") || !strings.Contains(string(out), "MapUpdate") {
		t.Errorf("want a MapUpdate decline, got:\n%s", out)
	}
}

// bufferSite returns the report for the fixture's 16-byte buffer handed to
// callee. The fixtures also allocate a channel that reaches callee, so the
// object type is part of the match.
func bufferSite(t *testing.T, name, callee string) lifetime.SiteReport {
	t.Helper()
	for _, s := range lifetime.Analyse(loadFixture(t, name), "test").Sites {
		if strings.Contains(s.Object, "[16]byte") && strings.Contains(s.EscapePath+strings.Join(s.Path, " "), callee) {
			return s
		}
	}
	t.Fatalf("%s: no buffer site reaching %s", name, callee)
	return lifetime.SiteReport{}
}

// F120-3 (OWN-004, P2, report only): the analyser proposes a release although
// the address stays reachable as a map key.
func TestOWN004NoReleaseCandidateForMapKey(t *testing.T) {
	knownDefect(t, "F120-3 OWN-004 P2")
	if s := bufferSite(t, "own004_release", "consume"); s.Decision == "candidate" {
		t.Errorf("decision %q with releases %+v", s.Decision, s.Releases)
	}
}

// F120-4 (OWN-003, P2, report only): a block release and an exit release lie
// on one path.
func TestOWN003OneReleasePerPath(t *testing.T) {
	knownDefect(t, "F120-4 OWN-003 P2")
	if s := bufferSite(t, "own003", "consume"); len(s.Releases) > 1 {
		t.Errorf("%d releases on the single return path: %+v", len(s.Releases), s.Releases)
	}
}

// F120-1 (ARCH-008, P0), root cause: eight call-result aliases hide a
// retention from the effects summary.
func TestARCH008EffectsAliasChainRetention(t *testing.T) {
	knownDefect(t, "F120-1 ARCH-008 P0")
	s := summaries(t, "arch008_effects")["keep"]
	if s.Known && !s.Params[0].Retained {
		t.Errorf("keep: known and not retained: %+v", s.Params[0])
	}
}

// F120-5 (ARCH-008, P1): the 64-round appendgen cap stops before borrowed
// storage reaches the append, which is then reported as in place.
func TestARCH008AppendgenRotation(t *testing.T) {
	knownDefect(t, "F120-5 ARCH-008 P1")
	for _, s := range appendgen.Analyse(loadFixture(t, "arch008_appendgen"), "test").Sites {
		if strings.HasSuffix(s.Function, ".long") && s.Class == appendgen.AppendInPlace {
			t.Errorf("long: classified %s; capacity is exceeded at run time", s.Class)
		}
	}
}

// F120-6 (CF-005, P3): past the round limit ComputeAll stays conservative but
// says nothing about the limit. This pins the conservative behaviour.
func TestCF005RoundLimitStaysConservative(t *testing.T) {
	s := summaries(t, "cf005")
	if !s["shallow0"].Known || s["shallow0"].Params[0].Retained {
		t.Errorf("shallow0: %+v", s["shallow0"])
	}
	if s["deep0"].Known {
		t.Errorf("deep0 converged: the round limit changed, revisit CF-005: %+v", s["deep0"])
	}
	for _, reason := range s["deep0"].UnknownReasons {
		if !strings.HasPrefix(reason, "callee_unknown:") {
			t.Errorf("deep0 now reports %q: revisit CF-005", reason)
		}
	}
	if !s["retain0"].Params[0].Retained {
		t.Errorf("retain0: retention lost past the round limit: %+v", s["retain0"])
	}
}

// F120-7 (ARCH-004, confirmed): on one program the lifetime analyser reports
// an escape while the slot analysis calls the same value reusable.
func TestARCH004LifetimeAndSlotEnginesAgree(t *testing.T) {
	knownDefect(t, "F120-7 ARCH-004")
	for _, name := range []string{"arch008_effects", "own004_slot"} {
		prog := loadFixture(t, name)
		escaped := false
		for _, s := range lifetime.Analyse(prog, "test").Sites {
			for _, r := range s.Reasons {
				escaped = escaped || (strings.Contains(s.Function, "Put") && r.Code == "store_escape")
			}
		}
		for _, s := range slotgen.Analyse(prog, "test").Sites {
			if escaped && len(s.Eligible) > 0 {
				t.Errorf("%s: slotgen eligible %v at %s while lifetime reports store_escape", name, s.Eligible, s.Position)
			}
		}
	}
}

func buildCmd(t *testing.T, name string) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), name)
	if out, err := testexec.Command("go", "build", "-o", bin, "../../../cmd/"+name).CombinedOutput(); err != nil {
		t.Fatalf("build %s: %v\n%s", name, err, out)
	}
	return bin
}

// reuseRun applies `golife reuse` with flags to the fixture and returns the
// stock and rewritten output.
func reuseRun(t *testing.T, bin, name string, flags ...string) (stock, rewritten string) {
	t.Helper()
	dir := fixture(t, name)
	out := t.TempDir()
	args := append(append([]string{"reuse"}, flags...), "-dir", dir, "-out", out, ".")
	if b, err := testexec.Command(bin, args...).CombinedOutput(); err != nil {
		t.Fatalf("golife reuse: %v\n%s", err, b)
	}
	stock = run(t, dir)
	overlay := filepath.Join(out, "overlay.json")
	if _, err := os.Stat(overlay); os.IsNotExist(err) {
		return stock, stock
	} else if err != nil {
		t.Fatal(err)
	}
	return stock, run(t, dir, "-overlay="+overlay)
}

// F120-1 and F120-2 are not confined to -slots: every reuse pass that trusts
// the effect summaries must preserve output. The -growth cases are declined
// by a separate AST check and pin that.
func TestReusePreservesRetainedStorage(t *testing.T) {
	bin := buildCmd(t, "golife")
	for _, tc := range []struct {
		fixture, finding string
		flags            []string
	}{
		{"default_chain", "F120-1 ARCH-008 P0", nil},
		{"default_key", "F120-2 OWN-004 P0", nil},
		{"typed_chain", "F120-1 ARCH-008 P0", []string{"-typed"}},
		{"typed_key_callee", "F120-2 OWN-004 P0", []string{"-typed"}},
		{"typed_key_field", "F120-2 OWN-004 P0", []string{"-typed"}},
		{"cohort_chain", "F120-1 ARCH-008 P0", []string{"-regions"}},
		{"cohort_key", "F120-2 OWN-004 P0", []string{"-regions"}},
		{"growth_chain", "", []string{"-growth"}},
		{"growth_key", "", []string{"-growth"}},
	} {
		t.Run(tc.fixture, func(t *testing.T) {
			if tc.finding != "" {
				knownDefect(t, tc.finding)
			}
			if stock, got := reuseRun(t, bin, tc.fixture, tc.flags...); got != stock {
				t.Errorf("rewritten output %q, stock %q", got, stock)
			}
		})
	}
}

// The same defects reach `alloy build -optimise`.
func TestAlloyBuildOptimisePreservesRetainedStorage(t *testing.T) {
	bin := buildCmd(t, "alloy")
	for _, tc := range []struct{ fixture, finding string }{
		{"default_chain", "F120-1 ARCH-008 P0"},
		{"default_key", "F120-2 OWN-004 P0"},
	} {
		t.Run(tc.fixture, func(t *testing.T) {
			knownDefect(t, tc.finding)
			dir := fixture(t, tc.fixture)
			out := filepath.Join(t.TempDir(), "app")
			cmd := testexec.Command(bin, "build", "-optimise", "-o", out, ".")
			cmd.Dir = dir
			if b, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("alloy build: %v\n%s", err, b)
			}
			got, err := testexec.Command(out).CombinedOutput()
			if err != nil {
				t.Fatalf("run: %v\n%s", err, got)
			}
			if stock := run(t, dir); string(got) != stock {
				t.Errorf("rewritten output %q, stock %q", got, stock)
			}
		})
	}
}
