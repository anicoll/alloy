package compare

import (
	"bufio"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/anicoll/alloy/internal/analysis"
	"github.com/anicoll/alloy/internal/appendgen"
	"github.com/anicoll/alloy/internal/lifetime"
	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/ownership"
	"github.com/anicoll/alloy/internal/ownership/decisions"
	"github.com/anicoll/alloy/internal/reclaim"
	"github.com/anicoll/alloy/internal/region"
	"github.com/anicoll/alloy/internal/reuse"
	"github.com/anicoll/alloy/internal/slotgen"
)

// baseline lists what 8c13d337a rewrote: "# fixture" for every program that was
// measured, then one line per strategy and allocation. Regenerate it only from
// that commit's strategies.
const baseline = "../../../docs/research/171/baseline-rewrites.txt"

// benches are the development workloads. The others under bench/ belong to the
// holdout or to nobody here, and are not read.
var benches = []string{"bench/slotcache", "bench/reusebuf", "bench/appendgrow", "bench/typedreuse", "bench/regioncohort"}

// records asks for every strategy's decisions on one program, without trust
// and without the compiler stack filter, so that as many sites as possible are
// compared.
func records(dir string) ([]ownership.Record, error) {
	ctx, opts, err := analyse(dir)
	if err != nil {
		return nil, err
	}
	return decisions.Build(decisions.Input{Ctx: ctx, Revision: "test", Options: opts})
}

func analyse(dir string) (*analysis.Context, reuse.Options, error) {
	pattern := "./..."
	if _, err := os.Stat(filepath.Join(dir, "go.mod")); err != nil {
		pattern = "."
	}
	prog, err := load.Load(load.Options{Dir: dir, Patterns: []string{pattern}})
	if err != nil {
		return nil, reuse.Options{}, err
	}
	ctx := analysis.Build(prog)
	plans := reclaim.BuildFrom(lifetime.AnalyseWith(ctx, "compare"), ctx, "compare")
	slots := slotgen.AnalyseForRewrite(ctx, "compare")
	slots.Switch = &slotgen.Switch{State: slotgen.StateUnsafe} // slot reuse is off without it
	return ctx, reuse.Options{
		Plans: plans, Typed: plans, Growth: true, Appends: appendgen.AnalyseWith(ctx, "compare"),
		Slots: slots, Regions: region.AnalyseWith(ctx, "compare"),
	}, nil
}

// The records are written by asking package ownership a second time. Under the
// assumptions that the rewrite's authority accepts, the second answer must be
// the one the rewrite obeyed: the plan, the append site or the region, each of
// which carries it.
func TestRecordsAgreeWithObeyedDecisions(t *testing.T) {
	defer debug.SetGCPercent(debug.SetGCPercent(400))
	authorised := map[string]int{}
	for _, name := range []string{
		"testdata/iterlife", "testdata/growth_loop", "testdata/typed_reuse", "testdata/region_cohort",
		"testdata/ownership171/typed_loaded", "testdata/ownership171/typed_self_reference",
		"testdata/ownership171/bytes_generic_iface", "testdata/ownership171/growth_generic_iface", "testdata/ownership171/regions_generic_iface",
	} {
		ctx, opts, err := analyse(filepath.Join("..", "..", "..", name))
		if err != nil {
			t.Fatal(err)
		}
		opts.Slots = nil // these records are the obeyed decisions themselves
		opts.AcceptAssumptions = []string{ownership.IONoRetain, ownership.DecoderNoRetain}
		recs, err := decisions.Build(decisions.Input{Ctx: ctx, Options: opts})
		if err != nil {
			t.Fatal(err)
		}
		obeyed := map[string]string{} // strategy and allocation -> assumptions, if authorised
		for _, p := range opts.Plans.Plans {
			var codes []string
			for _, a := range p.Assumptions {
				codes = append(codes, a.Code)
			}
			slices.Sort(codes)
			as := strings.Join(slices.Compact(codes), " ")
			switch p.Strategy {
			case reclaim.BufferReuse:
				obeyed[ownership.Bytes+" "+p.AllocationID] = as
			case reclaim.TypedReuse:
				obeyed[ownership.Typed+" "+p.AllocationID] = as
			}
		}
		for _, r := range opts.Regions.Regions {
			if r.Kind != region.KindCohort || r.Properties.Eligibility != region.Eligible || r.Strategy != "region_reuse" {
				continue
			}
			for _, m := range r.Members {
				if as, ok := obeyed[ownership.Bytes+" "+m.Site]; ok {
					obeyed[ownership.Regions+" "+m.Site] = as
				}
			}
		}
		ids := map[string]string{}
		for _, s := range ctx.AllocSites() {
			ids[s.Key.RelativeTo(ctx.Prog.ModuleRoot()).String()] = s.ID
		}
		implicit, _ := ctx.Graph.ImplicitSites()
		for _, s := range implicit {
			id := s.Key.RelativeTo(ctx.Prog.ModuleRoot()).String()
			ids[id] = id
			for _, a := range opts.Appends.Sites {
				if a.Function == s.Function.String() && a.Position == ctx.Graph.Position(s.Instr) && slices.Contains(a.Eligible, appendgen.GrowthReuse) {
					obeyed[ownership.Growth+" "+id] = ""
				}
			}
		}
		for _, r := range recs {
			if r.Operation != "" && strings.HasPrefix(r.Operation, "keep") {
				continue // the array of a field
			}
			key := r.Strategy + " " + ids[r.AllocationID.String()]
			as, ok := obeyed[key]
			got := slices.Clone(r.Assumptions)
			slices.Sort(got)
			if ok != (r.Decision == "authorise") || ok && as != strings.Join(got, " ") {
				t.Errorf("%s: %s: the record says %s %v, the rewrite obeyed %v %q", name, key, r.Decision, got, ok, as)
			}
			if ok {
				authorised[r.Strategy]++
			}
		}
	}
	for _, s := range []string{ownership.Bytes, ownership.Growth, ownership.Typed, ownership.Regions} {
		if authorised[s] == 0 {
			t.Errorf("no %s decision was authorised: nothing was compared", s)
		}
	}
}

// positives are programs in which each strategy must still rewrite something:
// a test that compares rewrites says nothing about a backend that makes none.
var positives = map[string]string{
	"testdata/iterlife":                  ownership.Bytes,
	"testdata/growth_loop":               ownership.Growth,
	"testdata/ownership171/slot_control": ownership.Slots,
	"testdata/slot_reuse":                ownership.Slots,
	"testdata/typed_reuse":               ownership.Typed,
	"testdata/region_cohort":             ownership.Regions,
	// What the fields hold is kept, here and in typed_reuse.
	"testdata/ownership171/typed_loaded": ownership.Typed,
}

// defects are programs whose output changes when a store in them is rewritten,
// or under typed_ the record, one for each way that was found. The default run
// has these.
var defects = []string{
	"slot_elemaddr_store", "slot_elemaddr_arg", "slot_global_addr", "slot_global_copy", "slot_convert",
	"slot_iface_method", "slot_generic_iface", "slot_result_field", "slot_shared_alloc",
	"order_stored_value", "order_callback",
	"typed_self_reference", "typed_child_parent", "typed_generic_iface",
}

// openFacts are facts that a record has to leave open, by themselves enough to
// decline it. Several checks decline most defects, so that nothing is rewritten
// does not show that each of them still works.
var openFacts = []struct{ program, strategy, fact, source, obligation string }{
	{"testdata/iterlife", ownership.Bytes, "channel_reference_transfer", ownership.SourceTrace, ownership.NoPublication},
	{"testdata/slot_reuse", ownership.Bytes, "store_escape", ownership.SourceEffects, ownership.NoRetention},
	{"testdata/growth_loop", ownership.Growth, ownership.Returned, ownership.SourceTrace, ownership.NoPublication},
	{"testdata/typed_reuse", ownership.Typed, "store_escape", ownership.SourceTrace, ownership.NoRetention},
	{"testdata/ownership171/typed_self_reference", ownership.Typed, ownership.StoredInside, ownership.SourceTrace, ownership.NoRetention},
	{"testdata/slot_reuse", ownership.Slots, ownership.Returned, ownership.SourceHolder, ownership.NoPublication},
	{"testdata/ownership171/slot_elemaddr_store", ownership.Slots, ownership.HolderPublished, ownership.SourceHolder, ownership.NoPublication},
	{"testdata/ownership171/slot_global_copy", ownership.Slots, ownership.HolderCopied, ownership.SourceHolder, ownership.NoRetention},
	{"testdata/ownership171/slot_convert", ownership.Slots, ownership.HolderConverted, ownership.SourceHolder, ownership.NoPublication},
}

// leavesOpen reports whether r declines and has the fact as a blocker that its
// obligation leaves open.
func leavesOpen(r ownership.Record, fact, source, obligation string) bool {
	return r.Decision == "decline" && slices.ContainsFunc(r.Blockers, func(b ownership.Blocker) bool {
		return b.Name == fact && b.Source == source && slices.ContainsFunc(r.Obligations, func(o ownership.Obligation) bool {
			return o.Name == obligation && o.Status == ownership.Open && slices.Contains(o.Evidence, b.Position)
		})
	})
}

// TestEnforcement compares what the backend rewrites with what the shared
// decision says, and both with the baseline commit. It fails when
//
//   - an allocation is rewritten that its decision declines;
//   - a slot store is rewritten in a program of testdata/ownership171 other than
//     the control, or a record of a typed defect. Each of those changes its
//     output when it is, whatever the decision says;
//   - an allocation is rewritten that the baseline did not rewrite;
//   - a strategy rewrites nothing in its control (positives);
//   - a record settles one of openFacts, or no longer has it;
//   - a record has a blocker without a position, or authorises over one that no
//     obligation discharges by a named proof.
//
// Losing another rewrite is reported, not failed: every loss is explained in
// docs/research/171. The default run has positives and defects and takes about
// 25 seconds of CPU time; this one has every fixture, in some minutes:
//
//	ALLOY_OWNERSHIP_ALL=1 go test ./internal/ownership/compare -run TestEnforcement -v
//
// ALLOY_OWNERSHIP_BASELINE names a file to write what is rewritten now, in the
// baseline's form.
func TestEnforcement(t *testing.T) {
	defer debug.SetGCPercent(debug.SetGCPercent(400)) // a fifth of the CPU time
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	var dirs []string
	add := func(name string) {
		if dir := filepath.Join(root, name); !slices.Contains(dirs, dir) {
			dirs = append(dirs, dir)
		}
	}
	for name := range positives {
		add(name)
	}
	for _, name := range defects {
		add("testdata/ownership171/" + name)
	}
	if os.Getenv("ALLOY_OWNERSHIP_ALL") == "1" {
		for _, b := range benches {
			add(b)
		}
		for _, dir := range fixtures(t) {
			name, err := filepath.Rel(root, dir)
			if err != nil {
				t.Fatal(err)
			}
			add(name)
		}
	}
	var (
		mu   sync.Mutex
		wg   sync.WaitGroup
		sem  = make(chan struct{}, 4)
		recs = map[string][]ownership.Record{}
	)
	for _, dir := range dirs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			name, _ := filepath.Rel(root, dir)
			rs, err := records(dir)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				t.Errorf("NOT COMPARED %s: %v", name, err)
				return
			}
			recs[name] = rs
		}()
	}
	wg.Wait()

	measured, before := readBaseline(t)
	type count struct{ kept, declined, authorised, factsOnly, lost, gained, records int }
	counts := map[string]*count{}
	controls := map[string]bool{}
	var now strings.Builder
	for _, name := range slices.Sorted(maps.Keys(recs)) {
		fmt.Fprintf(&now, "# %s\n", name)
		after := map[string]bool{}
		for _, r := range recs[name] {
			c := counts[r.Strategy]
			if c == nil {
				c = &count{}
				counts[r.Strategy] = c
			}
			c.records++
			for _, b := range r.Blockers {
				if b.Position == "" {
					t.Errorf("%s: %s of %s has no position", name, b.Name, r.AllocationID)
				}
				if r.Decision == "authorise" && !slices.ContainsFunc(r.Obligations, func(o ownership.Obligation) bool {
					return o.Status != ownership.Open && o.Proof != "" && slices.Contains(o.Evidence, b.Position)
				}) {
					t.Errorf("%s: %s is authorised over %s at %s without a proof", name, r.AllocationID, b.Name, b.Position)
				}
			}
			line := fmt.Sprintf("%s %s %s %s", name, r.Strategy, r.AllocationID.String(), r.SourcePosition)
			facts := slices.ContainsFunc(r.Blockers, func(b ownership.Blocker) bool {
				return b.Source == ownership.SourceTrace || b.Source == ownership.SourceEffects || b.Source == ownership.SourceHolder || b.Source == ownership.SourceID
			})
			switch rewritten := r.EmittedDiff != ""; {
			case rewritten && r.Decision == "authorise":
				c.kept++
			case rewritten:
				c.declined++
				var open []string
				for _, o := range r.Obligations {
					if o.Status == ownership.Open {
						open = append(open, o.Name)
					}
				}
				var why []string
				for _, b := range r.Blockers {
					why = append(why, b.Name+"@"+b.Position)
				}
				t.Errorf("REWRITTEN, DECLINED BY ITS DECISION %s: open %s: %s", line, strings.Join(open, ","), strings.Join(why, " "))
			case r.Decision == "authorise":
				c.authorised++
			case !facts:
				c.factsOnly++
			}
			if r.EmittedDiff == "" {
				continue
			}
			fixture, ours := strings.CutPrefix(name, "testdata/ownership171/")
			if r.Strategy == ownership.Slots && ours && positives[name] == "" ||
				r.Strategy == ownership.Typed && strings.HasPrefix(fixture, "typed_") && slices.Contains(defects, fixture) {
				t.Errorf("REWRITTEN, CHANGES THE OUTPUT %s", line)
			}
			if r.Strategy == positives[name] {
				controls[name] = true
			}
			after[line] = true
			fmt.Fprintln(&now, line)
			if measured[name] && !before[line] {
				c.gained++
				t.Errorf("NEWLY REWRITTEN %s", line)
			}
		}
		for line := range before {
			if f := strings.Fields(line); f[0] == name && !after[line] {
				counts[f[1]].lost++
				t.Logf("NO LONGER REWRITTEN %s", line)
			}
		}
	}
	for _, want := range openFacts {
		if !slices.ContainsFunc(recs[want.program], func(r ownership.Record) bool {
			return r.Strategy == want.strategy && leavesOpen(r, want.fact, want.source, want.obligation)
		}) {
			t.Errorf("NOT OPEN %s: no %s record leaves %s open for %s (%s)", want.program, want.strategy, want.obligation, want.fact, want.source)
		}
	}
	for name, strategy := range positives {
		if !controls[name] {
			t.Errorf("NOT REWRITTEN %s: no %s rewrite in the control", name, strategy)
		}
	}
	for _, s := range slices.Sorted(maps.Keys(counts)) {
		c := counts[s]
		t.Logf("%-8s %5d records: %d rewritten and authorised, %d rewritten but declined by the decision; against the baseline %d gained, %d lost; not rewritten: %d authorised (backend shape), %d with no shared fact (the strategy's own obligation is open)",
			s, c.records, c.kept, c.declined, c.gained, c.lost, c.authorised, c.factsOnly)
	}
	if p := os.Getenv("ALLOY_OWNERSHIP_BASELINE"); p != "" {
		if err := os.WriteFile(p, []byte(now.String()), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func readBaseline(t *testing.T) (measured, lines map[string]bool) {
	t.Helper()
	measured, lines = map[string]bool{}, map[string]bool{}
	f, err := os.Open(baseline)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for sc := bufio.NewScanner(f); sc.Scan(); {
		if name, ok := strings.CutPrefix(sc.Text(), "# "); ok {
			measured[name] = true
		} else {
			lines[sc.Text()] = true
		}
	}
	return measured, lines
}
