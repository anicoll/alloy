// Command pair runs paired, order-randomised benchmark trials of several
// configurations and reports each metric as a ratio to the first (baseline)
// configuration with a t 95% confidence interval on log ratios. A threshold
// claim needs at least 20 pairs in each of two sessions (audit PERF-002).
//
// Every configuration is a command that prints one JSON object of numeric
// metrics (see bench/reusebuf). Raw per-run results and the pinned
// environment are written to -out so a decision can be re-derived.
//
//	go run ./bench/pair -pairs 20 -out raw.json \
//	    -config stock="./stock -n=20000" -config generated="./gen -n=20000"
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/anicoll/alloy/bench/internal/hostinfo"
	"github.com/anicoll/alloy/bench/internal/stats"
)

type config struct {
	Name string   `json:"name"`
	Argv []string `json:"argv"`
}

type configs []config

func (c *configs) String() string { return "" }
func (c *configs) Set(v string) error {
	name, cmd, ok := strings.Cut(v, "=")
	if !ok || name == "" || cmd == "" {
		return fmt.Errorf("want name=command, got %q", v)
	}
	*c = append(*c, config{Name: name, Argv: strings.Fields(cmd)})
	return nil
}

type run struct {
	Pair    int                `json:"pair"`
	Config  string             `json:"config"`
	Order   int                `json:"order"`
	Metrics map[string]float64 `json:"metrics"`
}

type environment struct {
	GoVersion  string            `json:"go_version"`
	GOOS       string            `json:"goos"`
	GOARCH     string            `json:"goarch"`
	NumCPU     int               `json:"num_cpu"`
	CPUsAllow  string            `json:"cpus_allowed,omitempty"`
	GOMAXPROCS string            `json:"gomaxprocs_env"`
	GOGC       string            `json:"gogc_env"`
	GOMEMLIMIT string            `json:"gomemlimit_env"`
	Revision   string            `json:"source_revision,omitempty"`
	Dirty      bool              `json:"source_dirty"`
	Host       hostinfo.Static   `json:"host"`
	Start      hostinfo.State    `json:"state_at_start"`
	End        hostinfo.State    `json:"state_at_end"`
	GoEnv      map[string]string `json:"go_env,omitempty"`
	Seed       int64             `json:"seed"`
	Pairs      int               `json:"pairs"`
	Configs    []config          `json:"configs"`
	Extra      map[string]string `json:"extra,omitempty"`
	When       string            `json:"when"`
}

var metricOrder = []string{
	"cpu_ns_per_op", "wall_ns_per_op", "ops_per_sec", "p50_ns", "p99_ns", "p999_ns",
	"allocs_per_op", "bytes_per_op", "peak_rss_kb", "heap_inuse_bytes", "live_heap_bytes",
	"gc_cycles", "gc_pause_total_ns", "gc_cpu_sec", "gc_scan_bytes",
}

func main() {
	var cfgs configs
	flag.Var(&cfgs, "config", "name=command (repeatable; the first is the baseline)")
	pairs := flag.Int("pairs", 20, "paired trials per configuration (at least 20, in two sessions, for a threshold claim)")
	seed := flag.Int64("seed", 1, "seed for trial order")
	out := flag.String("out", "", "write raw measurements and environment here")
	flag.Parse()
	if len(cfgs) < 2 {
		fmt.Fprintln(os.Stderr, "pair: need at least two -config")
		os.Exit(2)
	}

	rng := rand.New(rand.NewSource(*seed))
	var host hostinfo.FS
	cpus := make([]int, runtime.NumCPU())
	for i := range cpus {
		cpus[i] = i
	}
	start := host.State(cpus)
	var runs []run
	for p := 0; p < *pairs; p++ {
		order := rng.Perm(len(cfgs))
		for pos, idx := range order {
			c := cfgs[idx]
			m, err := execute(c)
			if err != nil {
				fmt.Fprintf(os.Stderr, "pair: %s: %v\n", c.Name, err)
				os.Exit(1)
			}
			runs = append(runs, run{Pair: p, Config: c.Name, Order: pos, Metrics: m})
		}
	}

	// Correctness gate: when configurations report a checksum, every one
	// must agree with the baseline in every pair, or the comparison is void.
	for p := 0; p < *pairs; p++ {
		var want float64
		seen := false
		for _, r := range runs {
			if r.Pair != p {
				continue
			}
			sum, ok := r.Metrics["checksum"]
			if !ok {
				continue
			}
			if !seen {
				want, seen = sum, true
			} else if sum != want {
				fmt.Fprintf(os.Stderr, "pair: checksum mismatch in pair %d (%s): outputs differ from the other configurations\n", p, r.Config)
				os.Exit(1)
			}
		}
	}

	env := environment{
		GoVersion: runtime.Version(), GOOS: runtime.GOOS, GOARCH: runtime.GOARCH, NumCPU: runtime.NumCPU(),
		GOMAXPROCS: os.Getenv("GOMAXPROCS"), GOGC: os.Getenv("GOGC"), GOMEMLIMIT: os.Getenv("GOMEMLIMIT"),
		Seed: *seed, Pairs: *pairs, Configs: cfgs, When: time.Now().UTC().Format(time.RFC3339),
		Host: host.Static(), Start: start, End: host.State(cpus),
	}
	if b, err := exec.Command("go", "env", "-json").Output(); err == nil {
		_ = json.Unmarshal(b, &env.GoEnv)
	}
	if b, err := exec.Command("git", "status", "--porcelain").Output(); err == nil {
		env.Dirty = len(b) > 0
	}
	if b, err := os.ReadFile("/proc/self/status"); err == nil {
		for _, l := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(l, "Cpus_allowed_list:") {
				env.CPUsAllow = strings.TrimSpace(strings.TrimPrefix(l, "Cpus_allowed_list:"))
			}
		}
	}
	if b, err := exec.Command("git", "rev-parse", "HEAD").Output(); err == nil {
		env.Revision = strings.TrimSpace(string(b))
	}
	if *out != "" {
		data, _ := json.MarshalIndent(struct {
			Environment environment `json:"environment"`
			Runs        []run       `json:"runs"`
		}{env, runs}, "", "  ")
		if err := os.WriteFile(*out, append(data, '\n'), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "pair:", err)
			os.Exit(1)
		}
	}
	report(cfgs, runs, *pairs, env)
}

func execute(c config) (map[string]float64, error) {
	cmd := exec.Command(c.Argv[0], c.Argv[1:]...)
	cmd.Stderr = os.Stderr
	b, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	var raw map[string]any
	if err := json.Unmarshal(b, &raw); err != nil {
		return nil, fmt.Errorf("output is not JSON: %v", err)
	}
	m := map[string]float64{}
	for k, v := range raw {
		if f, ok := v.(float64); ok {
			m[k] = f
		}
	}
	return m, nil
}

func report(cfgs configs, runs []run, pairs int, env environment) {
	by := map[string][]map[string]float64{}
	for _, r := range runs {
		by[r.Config] = append(by[r.Config], r.Metrics)
	}
	base := cfgs[0].Name
	fmt.Printf("# Paired trials: %d pairs, order randomised (seed %d)\n\n", pairs, env.Seed)
	fmt.Printf("Go %s %s/%s, %d CPUs (allowed %s), GOMAXPROCS=%q GOGC=%q GOMEMLIMIT=%q, revision %s\n\n",
		env.GoVersion, env.GOOS, env.GOARCH, env.NumCPU, env.CPUsAllow, env.GOMAXPROCS, env.GOGC, env.GOMEMLIMIT, env.Revision)
	fmt.Printf("CPU %s, kernel %s, governor cpu0=%q, turbo %s, load %.2f at start and %.2f at end, dirty tree %v\n\n",
		env.Host.CPUModel, env.Host.Kernel, env.Start.Governor["0"], env.Start.Turbo, env.Start.Load1, env.End.Load1, env.Dirty)
	if pairs < 20 {
		fmt.Printf("**%d pairs: below the 20 needed for a threshold claim.**\n\n", pairs)
	}
	for _, c := range cfgs[1:] {
		fmt.Printf("## %s vs %s (ratio = %s / %s; below 1 is lower)\n\n", c.Name, base, c.Name, base)
		fmt.Println("| metric | median " + base + " | median " + c.Name + " | geometric mean ratio | 95% t CI |")
		fmt.Println("|---|---:|---:|---:|---|")
		for _, m := range metricOrder {
			a, b := column(by[base], m), column(by[c.Name], m)
			if len(a) == 0 || len(b) == 0 {
				continue
			}
			ratio := "undefined (zero or missing values) | -"
			if i, err := stats.Ratios(b, a); err == nil {
				ratio = fmt.Sprintf("%.3f | [%.3f, %.3f]", i.Estimate, i.Lo, i.Hi)
			}
			fmt.Printf("| %s | %s | %s | %s |\n", m, fmtNum(median(a)), fmtNum(median(b)), ratio)
		}
		fmt.Println()
	}
}

func column(rs []map[string]float64, key string) []float64 {
	var out []float64
	for _, r := range rs {
		if v, ok := r[key]; ok {
			out = append(out, v)
		}
	}
	return out
}

func median(x []float64) float64 {
	if len(x) == 0 {
		return 0
	}
	s := append([]float64{}, x...)
	sort.Float64s(s)
	if len(s)%2 == 1 {
		return s[len(s)/2]
	}
	return (s[len(s)/2-1] + s[len(s)/2]) / 2
}

func fmtNum(v float64) string {
	if v >= 1e6 || (v != 0 && v < 0.01) {
		return fmt.Sprintf("%.4g", v)
	}
	return fmt.Sprintf("%.2f", v)
}
