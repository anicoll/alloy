package main

import (
	"fmt"
	"slices"
	"sort"

	"github.com/anicoll/alloy/bench/internal/stats"
)

// Pass rule of PROTOCOL.md.
const (
	cpuUpperLimit = 0.90
	rssUpperLimit = 0.80
	p99Limit      = 1.05
	passesNeeded  = 2
)

// Verdicts.
const (
	VerdictContinue   = "continue"
	VerdictReconsider = "reconsider"
	VerdictNone       = "none"
)

// Comparison is one ratio of one metric. Undefined says why there is none.
type Comparison struct {
	*stats.Interval
	Undefined string `json:"undefined,omitempty"`
}

// WorkloadSession is one workload in one session.
type WorkloadSession struct {
	Session     int `json:"session"`
	ValidBlocks int `json:"valid_blocks"`
	Invalid     int `json:"invalid_blocks"`
	// Adjusted is exp(mean(d)) with d = ln(E/A) - ln(A'/A) = ln(E/A').
	Adjusted map[string]Comparison `json:"adjusted,omitempty"`
	// Ratios are E/A (unadjusted), A'/A, B/A, C/A and E/C.
	Ratios          map[string]map[string]Comparison `json:"ratios"`
	LayoutSensitive []string                         `json:"layout_sensitive,omitempty"`
	// Eliminated is measured, A minus E per operation. It says nothing
	// about transformed bytes, which the runner does not measure.
	EliminatedBytesPerOp  *float64 `json:"eliminated_bytes_per_op,omitempty"`
	EliminatedAllocsPerOp *float64 `json:"eliminated_allocs_per_op,omitempty"`
	// RSSSavedBytes is the mean A' minus E peak RSS (PERF-009).
	RSSSavedBytes *float64 `json:"peak_rss_saved_bytes,omitempty"`
}

// WorkloadResult is one workload's verdict.
type WorkloadResult struct {
	Name     string            `json:"name"`
	Sessions []WorkloadSession `json:"sessions"`
	Passes   bool              `json:"passes"`
	Why      []string          `json:"why"`
}

// Analysis is the analyse command's output.
type Analysis struct {
	Evidence bool `json:"evidence"`
	// Problems lists why no gate verdict is taken.
	Problems  []string         `json:"problems,omitempty"`
	Workloads []WorkloadResult `json:"workloads"`
	Verdict   string           `json:"verdict"`
}

// column returns, over the valid blocks, one configuration's metric.
func column(blocks []Block, config, metric string) []float64 {
	var out []float64
	for _, b := range blocks {
		for _, r := range b.Runs {
			if v, ok := r.Metrics[metric]; ok && r.Config == config {
				out = append(out, v)
			}
		}
	}
	return out
}

func compare(blocks []Block, num, den, metric string) Comparison {
	n, d := column(blocks, num, metric), column(blocks, den, metric)
	if len(n) != len(blocks) || len(d) != len(blocks) {
		return Comparison{Undefined: "missing values"}
	}
	i, err := stats.Ratios(n, d)
	if err != nil {
		return Comparison{Undefined: err.Error()}
	}
	return Comparison{Interval: &i}
}

func meanDifference(blocks []Block, a, b, metric string) *float64 {
	x, y := column(blocks, a, metric), column(blocks, b, metric)
	if len(x) == 0 || len(x) != len(y) {
		return nil
	}
	var sum float64
	for i := range x {
		sum += x[i] - y[i]
	}
	sum /= float64(len(x))
	return &sum
}

func workloadSession(s *Session, name string) WorkloadSession {
	var valid []Block
	ws := WorkloadSession{Session: s.Number, Ratios: map[string]map[string]Comparison{}}
	for _, b := range s.Blocks {
		switch {
		case b.Workload != name:
		case b.Status == BlockValid:
			valid = append(valid, b)
		case b.Status == BlockInvalid:
			ws.Invalid++
		}
	}
	ws.ValidBlocks = len(valid)
	metrics := map[string]bool{}
	for _, b := range valid {
		for _, r := range b.Runs {
			for k := range r.Metrics {
				metrics[k] = true
			}
		}
	}
	hasE := len(column(valid, "E", "cpu_ns_per_op")) > 0
	for _, p := range [][2]string{{"E", "A"}, {"A'", "A"}, {"B", "A"}, {"C", "A"}, {"E", "C"}} {
		if !hasE && p[0] == "E" {
			continue
		}
		m := map[string]Comparison{}
		for metric := range metrics {
			m[metric] = compare(valid, p[0], p[1], metric)
		}
		ws.Ratios[p[0]+"/"+p[1]] = m
	}
	for _, metric := range []string{"cpu_ns_per_op", "peak_rss_bytes", "p99_ns"} {
		if c := ws.Ratios["A'/A"][metric]; c.Interval != nil && (c.Lo < 0.95 || c.Hi > 1.05) {
			ws.LayoutSensitive = append(ws.LayoutSensitive, metric)
		}
	}
	if hasE {
		ws.Adjusted = map[string]Comparison{}
		for metric := range metrics {
			// Algebraically ln(E/A) - ln(A'/A) = ln(E/A').
			ws.Adjusted[metric] = compare(valid, "E", "A'", metric)
		}
		ws.EliminatedBytesPerOp = meanDifference(valid, "A", "E", "bytes_per_op")
		ws.EliminatedAllocsPerOp = meanDifference(valid, "A", "E", "allocs_per_op")
		ws.RSSSavedBytes = meanDifference(valid, "A'", "E", "peak_rss_bytes")
	}
	return ws
}

// pass applies the pass rule to both sessions of one workload.
func pass(sessions []WorkloadSession, correctness []string) (bool, []string) {
	if len(correctness) > 0 {
		return false, append([]string{"correctness criteria not met"}, correctness...)
	}
	if len(sessions) != 2 {
		return false, []string{"needs two sessions"}
	}
	below := func(metric string, limit float64) bool {
		for _, s := range sessions {
			c := s.Adjusted[metric]
			if s.ValidBlocks != sessionBlocks || c.Interval == nil || !(c.Hi < limit) {
				return false
			}
		}
		return true
	}
	cpu, rss := below("cpu_ns_per_op", cpuUpperLimit), below("peak_rss_bytes", rssUpperLimit)
	var why []string
	if cpu {
		why = append(why, "adjusted CPU/op upper bound below 0.90 in both sessions")
	}
	if rss {
		why = append(why, "adjusted peak RSS upper bound below 0.80 in both sessions (small heaps can show artefacts, PERF-009; see peak_rss_saved_bytes)")
	}
	ok := cpu || rss
	if !ok {
		why = append(why, "neither CPU/op nor peak RSS clears its limit in both sessions")
	}
	for _, s := range sessions {
		if c := s.Adjusted["p99_ns"]; c.Interval == nil || c.Estimate > p99Limit {
			ok = false
			why = append(why, fmt.Sprintf("session %d: adjusted p99 ratio above 1.05 or missing", s.Session))
		}
	}
	return ok, why
}

// sessionProblems lists why these sessions cannot give a gate verdict.
func sessionProblems(sessions []*Session) []string {
	var out []string
	if len(sessions) != 2 {
		out = append(out, fmt.Sprintf("need two sessions, have %d", len(sessions)))
	}
	for _, s := range sessions {
		if !s.Evidence {
			out = append(out, fmt.Sprintf("session %d is a dry run: NOT EVIDENCE", s.Number))
		}
		if s.Status != StatusComplete {
			out = append(out, fmt.Sprintf("session %d is %s: %s", s.Number, s.Status, s.Reason))
		}
		if len(s.Unmet) > 0 && s.Evidence {
			out = append(out, fmt.Sprintf("session %d has unmet preconditions", s.Number))
		}
		if s.ManifestSHA256 != frozenManifestSHA256 {
			out = append(out, fmt.Sprintf("session %d did not use the frozen manifest", s.Number))
		}
		if s.Holdout != "v2" || s.TargetBlocks != sessionBlocks {
			out = append(out, fmt.Sprintf("session %d is not a v2 holdout session of %d blocks", s.Number, sessionBlocks))
		}
	}
	if len(sessions) == 2 {
		a, b := sessions[0], sessions[1]
		if a.Host.BootID == b.Host.BootID {
			out = append(out, "sessions are not separated by a reboot")
		}
		if a.Host.CPUModel != b.Host.CPUModel || a.Host.MemTotal != b.Host.MemTotal {
			out = append(out, "sessions ran on different machines")
		}
		if a.ManifestSHA256 != b.ManifestSHA256 || a.AlloyRevision != b.AlloyRevision {
			out = append(out, "sessions used different manifests or Alloy revisions")
		}
		if a.RunnerRevision != b.RunnerRevision {
			out = append(out, "sessions used different runner revisions")
		}
	}
	return out
}

// Analyse computes every interval and, for two evidence sessions, the verdict.
// Void sessions may be given as well: they are not timed, but their
// correctness failures count.
func Analyse(all []*Session) Analysis {
	var sessions []*Session
	for _, s := range all {
		if s.Status != StatusVoid {
			sessions = append(sessions, s)
		}
	}
	a := Analysis{Problems: sessionProblems(sessions), Verdict: VerdictNone, Evidence: true}
	var names []string
	for _, s := range all {
		a.Evidence = a.Evidence && s.Evidence
		for _, n := range s.Workloads {
			if !slices.Contains(names, n) {
				names = append(names, n)
			}
		}
	}
	passes := 0
	for _, name := range names {
		w := WorkloadResult{Name: name}
		var correctness []string
		for _, s := range sessions {
			w.Sessions = append(w.Sessions, workloadSession(s, name))
		}
		for _, s := range all {
			if b := s.Built[name]; b != nil {
				correctness = append(correctness, b.Correctness...)
			}
			for _, blk := range s.Blocks {
				if blk.Workload == name && blk.Status == BlockCorrectness {
					correctness = append(correctness, blk.Causes...)
				}
			}
		}
		sort.Strings(correctness)
		w.Passes, w.Why = pass(w.Sessions, slices.Compact(correctness))
		if len(a.Problems) > 0 {
			w.Passes = false
		}
		if w.Passes {
			passes++
		}
		a.Workloads = append(a.Workloads, w)
	}
	if len(a.Problems) == 0 {
		a.Verdict = VerdictReconsider
		if passes >= passesNeeded {
			a.Verdict = VerdictContinue
		}
	}
	return a
}
