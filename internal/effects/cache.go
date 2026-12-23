package effects

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"golang.org/x/tools/go/ssa"

	"github.com/anicoll/alloy/internal/flow"
	"github.com/anicoll/alloy/internal/summary"
)

// RuleVersion identifies the summary rules. Bump it whenever a change to
// this package can alter any summary, so older cache entries stop matching.
const RuleVersion = "effects/7"

// CacheConfig configures ComputeCached.
type CacheConfig struct {
	// Dir holds the cache entries; empty disables storing and loading (the
	// summaries are still computed bottom-up and the stats still reported).
	Dir string
	// ToolVersion is the Alloy version; part of every key.
	ToolVersion string
	// Contracts identifies the trusted-contract configuration in force
	// (empty when none). Summaries computed under different contracts
	// must never be shared.
	Contracts string
}

// PackageEvent records how one package's summaries were obtained.
type PackageEvent struct {
	Package   string `json:"package"`
	Key       string `json:"key"`
	Hit       bool   `json:"hit"`
	Functions int    `json:"functions"`
	// Reason says why a miss happened: "absent", "corrupt", "mismatch" or
	// "incomplete" (the entry lacks a function this run needs).
	Reason string `json:"reason,omitempty"`
}

// CacheStats reports what a cached computation did.
type CacheStats struct {
	Hits     int            `json:"hits"`
	Misses   int            `json:"misses"`
	Packages []PackageEvent `json:"packages"`
	// Elapsed is the wall time of the summary computation only.
	ElapsedNanos int64 `json:"elapsed_ns"`
	// PeakSysBytes is the Go runtime's total memory obtained from the OS
	// by the end of the computation, an upper-bound proxy for peak
	// analyser memory (the runtime rarely returns memory).
	PeakSysBytes uint64 `json:"peak_sys_bytes"`
	// Widened lists packages left out because a resource limit widened
	// them to unknown; they have no summaries and are never cached.
	Widened []string `json:"widened_to_unknown,omitempty"`
	// Bypassed explains why the cache was not consulted or written.
	Bypassed string `json:"bypassed,omitempty"`
}

// Elapsed is the computation's wall time.
func (s *CacheStats) Elapsed() time.Duration { return time.Duration(s.ElapsedNanos) }

type cacheEntry struct {
	Key       string     `json:"key"`
	Rule      string     `json:"rule"`
	Package   string     `json:"package"`
	Summaries []*Summary `json:"summaries"`
}

// ComputeCached computes summaries bottom-up: packages in import order,
// each package's fixed point seeing its imports' summaries as final. Every
// package's result is cached under a key that covers everything that can
// change it: toolchain, Alloy and rule versions, platform, build flags,
// module and version, the package's source bytes, the contract
// configuration, and the keys of the dependency summaries it consumed.
// A function summary depends only on those (local-mode tracing never
// looks at callers), so an entry is reusable by any application, and holds
// every function (including generic instantiations) any run needed; a run
// that needs a function the entry lacks is a miss and extends the entry.
// A stale or incomplete entry therefore cannot match. When -max-functions
// widened part of the graph, summaries would depend on which callees were
// dropped, so the cache is bypassed entirely.
func ComputeCached(g *flow.Graph, cfg CacheConfig) (Summaries, *CacheStats, error) {
	start := time.Now()
	stats := &CacheStats{}
	groups := map[string][]*ssa.Function{}
	for _, fn := range g.Functions {
		pkg := packageOf(fn)
		groups[pkg] = append(groups[pkg], fn)
	}
	if g.Prog.ScopeResult != nil {
		for _, w := range g.Prog.ScopeResult.Widened {
			stats.Widened = append(stats.Widened, w.Path)
		}
	}
	dir := cfg.Dir
	if g.Prog.ScopeResult != nil && g.Prog.ScopeResult.LimitHit {
		dir = ""
		stats.Bypassed = "function limit reached: summaries depend on which callees were widened to unknown"
	}
	keys := map[string]string{}
	var keyOf func(pkg string) (string, error)
	visiting := map[string]bool{}
	keyOf = func(pkg string) (string, error) {
		if k, ok := keys[pkg]; ok {
			return k, nil
		}
		if visiting[pkg] {
			return "", fmt.Errorf("import cycle through %s", pkg)
		}
		visiting[pkg] = true
		defer delete(visiting, pkg)
		k, err := packageKey(g, cfg, pkg, groups, keyOf)
		if err != nil {
			return "", err
		}
		keys[pkg] = k
		return k, nil
	}

	order, err := topoOrder(g, groups)
	if err != nil {
		return nil, nil, err
	}
	out := Summaries{}
	for _, pkg := range order {
		fns := groups[pkg]
		key, err := keyOf(pkg)
		if err != nil {
			return nil, nil, err
		}
		ev := PackageEvent{Package: pkg, Key: key, Functions: len(fns)}
		if sums, reason := loadEntry(dir, key, pkg, fns); sums != nil {
			ev.Hit = true
			for fn, s := range sums {
				out[fn] = s
			}
			stats.Hits++
		} else {
			ev.Reason = reason
			stats.Misses++
			computeGroup(g, fns, out)
			if dir != "" {
				if err := storeEntry(dir, key, pkg, fns, out); err != nil {
					return nil, nil, err
				}
			}
		}
		stats.Packages = append(stats.Packages, ev)
	}
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	stats.PeakSysBytes = ms.Sys
	stats.ElapsedNanos = int64(time.Since(start))
	return out, stats, nil
}

// computeGroup iterates the summaries of one package's functions (maxRounds).
// Those of imported packages, already in out, are treated as final.
func computeGroup(g *flow.Graph, fns []*ssa.Function, out Summaries) {
	for _, fn := range fns {
		out[fn] = &Summary{Function: fn.String(), Evidence: summary.EvidenceUnknown, Known: false, UnknownReasons: []string{"not yet analysed"}}
	}
	for round := 0; round < maxRounds; round++ {
		next := Summaries{}
		for _, fn := range fns {
			next[fn] = computeOne(g, fn, out)
		}
		same := true
		for _, fn := range fns {
			a, _ := json.Marshal(out[fn])
			b, _ := json.Marshal(next[fn])
			if string(a) != string(b) {
				same = false
				break
			}
		}
		for fn, s := range next {
			out[fn] = s
		}
		if same {
			return
		}
	}
}

func topoOrder(g *flow.Graph, groups map[string][]*ssa.Function) ([]string, error) {
	var pkgs []string
	for p := range groups {
		pkgs = append(pkgs, p)
	}
	sort.Strings(pkgs)
	var order []string
	state := map[string]int{}
	var visit func(p string) error
	visit = func(p string) error {
		switch state[p] {
		case 1:
			return fmt.Errorf("import cycle through %s", p)
		case 2:
			return nil
		}
		state[p] = 1
		for _, imp := range g.Prog.Facts[p].Imports {
			if _, in := groups[imp]; in {
				if err := visit(imp); err != nil {
					return err
				}
			}
		}
		state[p] = 2
		order = append(order, p)
		return nil
	}
	for _, p := range pkgs {
		if err := visit(p); err != nil {
			return nil, err
		}
	}
	return order, nil
}

func packageKey(g *flow.Graph, cfg CacheConfig, pkg string, groups map[string][]*ssa.Function, keyOf func(string) (string, error)) (string, error) {
	h := sha256.New()
	line := func(format string, args ...any) { fmt.Fprintf(h, format+"\n", args...) }
	o := g.Prog.OriginOf(pkg)
	line("rule=%s", RuleVersion)
	line("tool=%s", cfg.ToolVersion)
	line("go=%s %s/%s", runtime.Version(), runtime.GOOS, runtime.GOARCH)
	line("flags=%s", strings.Join(g.Prog.Options.BuildFlags, " "))
	line("contracts=%s|%s", cfg.Contracts, g.Prog.Contracts.ID())
	line("pkg=%s module=%s@%s class=%s", pkg, o.Module, o.Version, o.Class)
	facts := g.Prog.Facts[pkg]
	for _, f := range facts.Files {
		data, err := os.ReadFile(f)
		if err != nil {
			return "", fmt.Errorf("fingerprint %s: %w", pkg, err)
		}
		sum := sha256.Sum256(data)
		line("src=%s %s", filepath.Base(f), hex.EncodeToString(sum[:]))
	}
	for _, imp := range facts.Imports {
		if _, in := groups[imp]; in {
			k, err := keyOf(imp)
			if err != nil {
				return "", err
			}
			line("dep=%s %s", imp, k)
		} else {
			line("out=%s %s", imp, g.Prog.OriginOf(imp).Class)
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func entryPath(dir, key string) string { return filepath.Join(dir, key+".json") }

// loadEntry returns the cached summaries for a package, or nil and the
// reason it could not be used. Anything that does not match the expected
// key, package and function set exactly is a miss.
func loadEntry(dir, key, pkg string, fns []*ssa.Function) (Summaries, string) {
	if dir == "" {
		return nil, "absent"
	}
	data, err := os.ReadFile(entryPath(dir, key))
	if err != nil {
		return nil, "absent"
	}
	var e cacheEntry
	if err := json.Unmarshal(data, &e); err != nil {
		return nil, "corrupt"
	}
	if e.Key != key || e.Rule != RuleVersion || e.Package != pkg {
		return nil, "mismatch"
	}
	byName := map[string]*Summary{}
	for _, s := range e.Summaries {
		if s == nil {
			return nil, "corrupt"
		}
		byName[s.Function] = s
	}
	out := Summaries{}
	for _, fn := range fns {
		s, ok := byName[fn.String()]
		if !ok {
			return nil, "incomplete"
		}
		out[fn] = s
	}
	return out, ""
}

func storeEntry(dir, key, pkg string, fns []*ssa.Function, sums Summaries) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	e := cacheEntry{Key: key, Rule: RuleVersion, Package: pkg}
	have := map[string]bool{}
	for _, fn := range fns {
		e.Summaries = append(e.Summaries, sums[fn])
		have[fn.String()] = true
	}
	// Extend, never shrink: keep what earlier runs of other applications
	// stored under the same key.
	if old, err := os.ReadFile(entryPath(dir, key)); err == nil {
		var prev cacheEntry
		if json.Unmarshal(old, &prev) == nil && prev.Key == key && prev.Rule == RuleVersion && prev.Package == pkg {
			for _, s := range prev.Summaries {
				if s != nil && !have[s.Function] {
					e.Summaries = append(e.Summaries, s)
				}
			}
		}
	}
	sort.Slice(e.Summaries, func(i, j int) bool { return e.Summaries[i].Function < e.Summaries[j].Function })
	data, err := json.Marshal(e)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "tmp-*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), entryPath(dir, key))
}
