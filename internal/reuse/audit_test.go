package reuse

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/appendgen"
	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/reclaim"
	"github.com/anicoll/alloy/internal/region"
	"github.com/anicoll/alloy/internal/slotgen"
)

// Regression fixtures for the #92 audit. Every program under testdata/audit
// is valid Go whose output a correct transformation must not change. Each
// is rewritten with the engine configuration that exposed the defect, built
// with an overlay, and its output compared with the original's.
type auditCase struct {
	dir    string
	config string
	// transformed, when positive, is the number of sites that must still be
	// rewritten (so a fix cannot pass by declining everything).
	transformed int
	// rejected, when set, must be a substring of the Reason of some site.
	rejected string
}

func auditOptions(t *testing.T, config string, prog *load.Program) Options {
	t.Helper()
	opts := Options{MaxRetain: 1 << 20}
	switch config {
	case "legacy", "plan":
		// "legacy" cases predate plan-only eligibility (#118): they now
		// run in plan mode, and the output comparison below still pins
		// that the rewrite preserves behaviour.
		opts.Plans = reclaim.Build(prog, "test")
	case "typed":
		set := reclaim.Build(prog, "test")
		opts.Plans, opts.Typed = set, set
	case "regions":
		opts.Plans = reclaim.Build(prog, "test")
		opts.Regions = region.Analyse(prog, "test")
	case "legacy+regions":
		opts.Plans = reclaim.Build(prog, "test")
		opts.Regions = region.Analyse(prog, "test")
	case "growth":
		opts.Growth = true
		opts.Plans = reclaim.Build(prog, "test")
		opts.Appends = appendgen.Analyse(prog, "test")
	case "growth+slots":
		opts.Growth = true
		opts.Plans = reclaim.Build(prog, "test")
		opts.Appends = appendgen.Analyse(prog, "test")
		opts.Slots = slotgen.Analyse(prog, "test")
		opts.Slots.Switch = &slotgen.Switch{State: slotgen.StateUnsafe} // slot reuse is off without it
	default:
		t.Fatalf("unknown config %q", config)
	}
	return opts
}

func copyFixture(t *testing.T, name string) string {
	t.Helper()
	src := filepath.Join("testdata", "audit", name)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module auditcase\n\ngo 1.23\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ents, err := os.ReadDir(src)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		b, err := os.ReadFile(filepath.Join(src, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, e.Name()), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestAuditFixturesKeepBehaviour(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds programs")
	}
	cases := []auditCase{
		{"own002_generic_bytes", "plan", 0, "generic instantiations"},
		{"own002_generic_order", "plan", 0, "generic instantiations"},
		{"own002_nested_make", "plan", 0, "alias_stored"},
		{"own002_generic_typed", "typed", 0, "generic instantiations"},
		{"tr001_byte_plan_first", "plan", 0, "generic instantiations"},
		{"tr001_typed", "typed", 0, "generic instantiations"},
		{"tr001_regions", "regions", 0, ""},
		{"tr001_regions", "legacy+regions", 0, ""},
		{"st005_regions_nil", "regions", 2, ""},
		{"st005_regions_nil_mine", "regions", 2, ""},
		{"tr003_pkg_cap", "plan", 0, "predeclared identifier cap"},
		{"tr003_pkg_cap_varying", "plan", 0, "predeclared identifier cap"},
		{"tr003_pkg_cap_varying", "legacy", 0, "predeclared identifier cap"},
		{"tr003_local_cap", "plan", 0, "predeclared identifier cap"},
		{"tr002_two_files", "plan", 2, ""},
		{"own002_generic_benign", "plan", 1, ""},
		{"tr002_two_files", "legacy", 2, ""},
		{"tr005_growth_with_make", "growth", 0, "overlap"},
		{"tr005_growth_with_slot", "growth+slots", 0, "overlap"},
		{"tr005_growth_with_slot_global", "growth+slots", 0, ""},
		{"rt002_recursion", "plan", 0, "retained_across_unproven_call"},
		{"rt002_recursion_mine", "plan", 0, "retained_across_unproven_call"},
		{"rt002_recursion_mine", "legacy", 0, "retained_across_unproven_call"},
		{"rt002_callback", "plan", 0, "retained_across_unproven_call"},
		{"rt002_callback", "legacy", 0, "retained_across_unproven_call"},
		{"rt002_closure", "plan", 0, "retained_across_unproven_call"},
		{"rt002_funcvalue", "plan", 0, "retained_across_unproven_call"},
		{"rt002_generic", "plan", 0, "retained_across_unproven_call"},
		{"rt002_iface", "plan", 0, "retained_across_unproven_call"},
		{"rt002_methodvalue", "plan", 0, "retained_across_unproven_call"},
		{"rt002_ctl_method", "plan", 0, "retained_across_unproven_call"},
		{"rt002_ctl_mutual", "plan", 0, "retained_across_unproven_call"},
		{"rt002_ctl_iife", "plan", 0, ""},
		{"rt002_ctl_generic_implicit", "plan", 0, "retained_across_unproven_call"},
		{"tr002_names", "plan", 5, ""},
		{"tr002_names", "legacy", 5, ""},
		{"rt002w_passdown", "plan", 0, "retained_across_unproven_call"},
		{"rt002w_passdown", "legacy", 0, "retained_across_unproven_call"},
		// Safe in principle (the recursive call precedes the buffer's last use,
		// so stock retains the same), but not provable without a precise
		// liveness analysis, so it declines.
		{"rt002w_live_call", "plan", 0, "retained_across_unproven_call"},
		{"rt002w_live_call", "legacy", 0, "retained_across_unproven_call"},
		{"fm001_go", "legacy", 0, "goroutine_argument"},
		{"fm001_defer", "legacy", 0, "deferred_use"},
		{"fm002_paren", "legacy", 0, "alias_stored"},
		{"fm002_amp_paren", "legacy", 0, "alias_stored"},
	}
	// Every re-entry route the audit found (func values, closures, embedded
	// interfaces, reflection, channels, standard-library callbacks) must keep
	// the program's output under the plan engine.
	ents, err := os.ReadDir(filepath.Join("testdata", "audit"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), "rt002v_") || strings.HasPrefix(e.Name(), "rt002x_") {
			cases = append(cases, auditCase{e.Name(), "plan", 0, ""})
		}
	}
	for _, c := range cases {
		t.Run(c.dir+"/"+c.config, func(t *testing.T) {
			dir := copyFixture(t, c.dir)
			want := runProgram(t, dir, "")
			prog, err := load.Load(load.Options{Dir: dir, Patterns: []string{"."}})
			if err != nil {
				t.Fatal(err)
			}
			res, err := Transform(prog.Packages, auditOptions(t, c.config, prog))
			if err != nil {
				t.Fatalf("transform: %v", err)
			}
			n := 0
			for _, s := range res.Sites {
				if s.Transformed {
					n++
				}
			}
			if c.transformed > 0 && n < c.transformed {
				t.Fatalf("only %d sites transformed, want at least %d: %+v", n, c.transformed, res.Sites)
			}
			if c.rejected != "" {
				found := false
				for _, st := range res.Sites {
					found = found || !st.Transformed && strings.Contains(st.Reason, c.rejected)
				}
				if !found {
					t.Fatalf("no site rejected for %q: %+v", c.rejected, res.Sites)
				}
			}
			got := want
			if len(res.Files) > 0 {
				got = runProgram(t, dir, overlayFor(t, res))
			}
			if got != want {
				t.Fatalf("rewrite changed behaviour (%d sites transformed)\nwant %q\n got %q\nsites %+v", n, want, got, res.Sites)
			}
		})
	}
}
