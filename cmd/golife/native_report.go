package main

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/anicoll/alloy/internal/nativetransform"
	"github.com/anicoll/alloy/internal/reclaim"
)

// nativeJSON is the machine-readable result of `run -shadow=native`.
// complete is true only when the run finished and the instrumentation
// reported no coverage gaps; it is not a soundness claim.
type nativeJSON struct {
	Mode string `json:"mode"`
	// Seeded is the -plan-mutate fault of this run, and SeededFunctions what a
	// drop-summary fault names.
	Seeded              string            `json:"seeded_mutation,omitempty"`
	SeededFunctions     []string          `json:"seeded_functions,omitempty"`
	AllocationsObserved int               `json:"allocations_observed"`
	LogicalReleases     int               `json:"logical_releases"`
	AccessesObserved    int               `json:"accesses_observed"`
	Violations          int               `json:"violations"`
	ViolationDetails    []NativeViolation `json:"violation_details,omitempty"`
	CoverageGaps        int               `json:"coverage_gaps"`
	Gaps                []string          `json:"gaps,omitempty"`
	PlanValidated       int               `json:"plan_validated"`
	PlanAmbiguous       int               `json:"plan_ambiguous"`
	// PlanSites is the per-plan verdict in -plan=reclaim mode.
	PlanSites []planSiteStatus `json:"plan_sites,omitempty"`
	// Regions summarises region events in -plan=regions mode.
	Regions *regionEvents `json:"regions,omitempty"`
	// Generations summarises dynamic backing-storage evolution (issue #75).
	Generations *generationEvents `json:"generations,omitempty"`
	Complete    bool              `json:"complete"`
	// Scope says what a clean result covers: this one execution, not the
	// program (#92 closeout, RPT-005).
	Scope string `json:"scope"`
	// ReportMissing is true when the instrumented program never printed its
	// report, so zero violations is not a result.
	ReportMissing bool            `json:"report_missing,omitempty"`
	Overhead      *overheadReport `json:"overhead,omitempty"`
}

// overheadReport compares the original and instrumented program wall time.
// It is measured separately from verification and includes process start and
// the instrumentation's own event printing at exit.
type overheadReport struct {
	Runs           int     `json:"runs"`
	BaselineMillis float64 `json:"baseline_ms"`
	NativeMillis   float64 `json:"instrumented_ms"`
	Ratio          float64 `json:"ratio"`
}

// parseNativeGaps returns the modelling gaps the instrumented program itself
// observed at run time (operations the instrumentation did not see).
func parseNativeGaps(output string) []string {
	var gaps []string
	const prefix = "ALLOY GAP: "
	for _, line := range strings.Split(output, "\n") {
		if i := strings.Index(line, prefix); i >= 0 {
			gaps = append(gaps, "runtime: "+strings.TrimSpace(line[i+len(prefix):]))
		}
	}
	return gaps
}

// parseNativeOutput extracts events and violations from the instrumented
// program's output.
func parseNativeOutput(output string) ([]NativeEvent, []NativeViolation) {
	var events []NativeEvent
	var violations []NativeViolation
	const evPrefix = "ALLOY EVENT: "
	const vPrefix = "ALLOY LIFETIME VIOLATION: "
	for _, line := range strings.Split(output, "\n") {
		if idx := strings.Index(line, evPrefix); idx >= 0 {
			f := strings.Fields(line[idx+len(evPrefix):])
			if len(f) < 5 {
				continue
			}
			var seq, g, id int
			if _, err := fmt.Sscanf(f[0], "%d", &seq); err != nil {
				continue
			}
			if _, err := fmt.Sscanf(f[1], "%d", &g); err != nil {
				continue
			}
			if _, err := fmt.Sscanf(f[3], "%d", &id); err != nil {
				continue
			}
			events = append(events, NativeEvent{Seq: seq, Goroutine: g, Kind: f[2], ObjectID: id, Pos: f[4]})
		} else if idx := strings.Index(line, vPrefix); idx >= 0 {
			rest := line[idx+len(vPrefix):]
			if dash := strings.Index(rest, " - "); dash >= 0 {
				violations = append(violations, NativeViolation{Code: rest[:dash], Message: rest[dash+3:]})
			}
		}
	}
	return events, violations
}

// generationEvents counts what appends did to backing storage at run time.
type generationEvents struct {
	AppendsInPlace int `json:"appends_in_place"`
	AppendsGrown   int `json:"appends_grown"`
	// Generations is the number of backing allocations created by growth;
	// Retired how many of them (or their predecessors) the plan retired.
	Generations int `json:"generations"`
	Retired     int `json:"retired"`
}

// summariseGenerations returns nil when the run observed no append.
func summariseGenerations(events []NativeEvent) *generationEvents {
	var g generationEvents
	for _, e := range events {
		switch e.Kind {
		case "append_in_place":
			g.AppendsInPlace++
		case "append_grow":
			g.AppendsGrown++
		case "generation_replace":
			g.Generations++
		case "generation_retire":
			g.Retired++
		}
	}
	if g == (generationEvents{}) {
		return nil
	}
	return &g
}

func countKinds(events []NativeEvent) (allocs, releases, accesses int) {
	for _, e := range events {
		switch e.Kind {
		case "alloc", "alloc_placed":
			allocs++
		case "release", "duplicate_release":
			releases++
		case "access", "access_after_release":
			accesses++
		}
	}
	return
}

// overheadRunTimeout bounds each timed overhead execution.
const overheadRunTimeout = 2 * time.Minute

// measureOverhead builds the original sources and times them against the
// instrumented binary, in the language version of their module. It returns the
// median of runs executions of each.
func measureOverhead(tmpDir, goVersion string, buildFlags []string, files []nativetransform.SourceFile, instrumentedBin string, runs int) (*overheadReport, error) {
	dir := filepath.Join(tmpDir, "orig")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	for _, f := range files {
		if err := os.WriteFile(filepath.Join(dir, f.Name), f.Src, 0o644); err != nil {
			return nil, err
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module alloy/shadow/orig\n\ngo "+strings.TrimPrefix(cmp.Or(goVersion, "go1.21"), "go")+"\n"), 0o644); err != nil {
		return nil, err
	}
	bin := filepath.Join(dir, "baseline")
	if b := runBounded(dir, buildStepTimeout, "go", slices.Concat([]string{"build", "-o", bin}, buildFlags, []string{"."})...); b.Err != nil {
		return nil, fmt.Errorf("build baseline%s: %v\n%s", timedOutNote(b, buildStepTimeout), b.Err, b.Output)
	}
	median := func(path string) float64 {
		var ds []float64
		for i := 0; i < runs; i++ {
			start := time.Now()
			_ = runBounded(dir, overheadRunTimeout, path).Err
			ds = append(ds, float64(time.Since(start).Microseconds())/1000)
		}
		sort.Float64s(ds)
		return ds[len(ds)/2]
	}
	base := median(bin)
	nat := median(instrumentedBin)
	ratio := 0.0
	if base > 0 {
		ratio = nat / base
	}
	return &overheadReport{Runs: runs, BaselineMillis: base, NativeMillis: nat, Ratio: ratio}, nil
}

// resolvePlanSites fills each reclamation plan's observed status from the
// run: allocations and generations seen at its allocation line, and the
// violations whose message names that allocation.
func resolvePlanSites(sites []planSiteStatus, events []NativeEvent, violations []NativeViolation, unobserved bool) []planSiteStatus {
	for i := range sites {
		st := &sites[i]
		if st.Native == "not_instrumented" {
			continue
		}
		key := fmt.Sprintf("%s:%d", st.file, st.line)
		for _, e := range events {
			if e.Kind == "alloc" && (e.Pos == key || strings.HasSuffix(e.Pos, "/"+key)) {
				st.Allocations++
			}
		}
		st.Generations = st.Allocations
		for _, v := range violations {
			if strings.Contains(v.Message, "allocated at "+key) || strings.Contains(v.Message, "allocated at "+filepath.Dir(key)+"/"+key) || strings.Contains(v.Message, " "+key+";") {
				st.Violations++
			}
		}
		switch {
		case st.Allocations == 0:
			st.Native = "not_executed"
		case st.Violations > 0:
			st.Native = "violated"
		case unobserved:
			st.Native = reclaim.Unvalidated
			st.Reason = "the run left statements unobserved (see coverage gaps)"
		default:
			st.Native = reclaim.ObservedClean
		}
	}
	return sites
}

// regionEvents counts the logical region events of a run. Generations of a
// region are its resets plus one.
type regionEvents struct {
	Created     int `json:"created"`
	Allocations int `json:"allocations"`
	Releases    int `json:"releases"`
	Resets      int `json:"resets"`
	Generations int `json:"generations"`
}

func summariseRegions(events []NativeEvent) *regionEvents {
	r := &regionEvents{}
	for _, e := range events {
		switch e.Kind {
		case "region_create":
			r.Created++
		case "region_allocate":
			r.Allocations++
		case "region_release":
			r.Releases++
		case "region_reset":
			r.Resets++
		}
	}
	if r.Created == 0 {
		return nil
	}
	r.Generations = r.Created + r.Resets
	return r
}
