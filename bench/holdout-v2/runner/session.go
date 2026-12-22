package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/anicoll/alloy/bench/internal/hostinfo"
)

const (
	sessionBlocks     = 20
	maxReplacements   = 10
	maxUtilisation    = 0.05
	maxStartLoad      = 1.0
	utilisationWindow = 5 * time.Second
	idleTimeout       = 30 * time.Minute
	runTimeout        = 30 * time.Minute
)

// Block and session statuses.
const (
	BlockValid       = "valid"
	BlockInvalid     = "invalid"
	BlockCorrectness = "correctness_failure"

	StatusRunning  = "running"
	StatusComplete = "complete"
	StatusVoid     = "void"
)

// Config is one session's command line.
type Config struct {
	Manifest, Harness, Out, Work string
	AlloyDir, AlloyRevision      string
	Number, Blocks               int
	Seed                         uint64
	CPUs                         []int
	DryRun                       bool
}

// Run is one process: a configuration of one block.
type Run struct {
	Config   string             `json:"config"`
	Metrics  map[string]float64 `json:"metrics,omitempty"`
	Checksum string             `json:"checksum,omitempty"`
	Error    string             `json:"error,omitempty"`
	// Signal names the signal that killed the process.
	Signal string `json:"signal,omitempty"`
}

// Block is one attempted block, valid or not.
type Block struct {
	Index    int            `json:"index"`
	Workload string         `json:"workload"`
	Order    []string       `json:"order"`
	Status   string         `json:"status"`
	Causes   []string       `json:"causes,omitempty"`
	Start    time.Time      `json:"start"`
	Before   hostinfo.State `json:"before"`
	After    hostinfo.State `json:"after"`
	UtilPre  float64        `json:"utilisation_before"`
	UtilPost float64        `json:"utilisation_after"`
	Runs     []Run          `json:"runs"`
}

// Session is raw.json.
type Session struct {
	Evidence       bool              `json:"evidence"`
	Notice         string            `json:"notice"`
	Number         int               `json:"session"`
	Status         string            `json:"status"`
	Reason         string            `json:"reason,omitempty"`
	Holdout        string            `json:"holdout"`
	ManifestSHA256 string            `json:"manifest_sha256"`
	Seed           uint64            `json:"seed"`
	TargetBlocks   int               `json:"blocks_per_workload"`
	Started        time.Time         `json:"started"`
	CPUs           []int             `json:"cpus"`
	Host           hostinfo.Static   `json:"host"`
	StartState     hostinfo.State    `json:"state_at_start"`
	GoEnv          map[string]string `json:"go_env"`
	RunnerRevision string            `json:"runner_revision"`
	AlloyRevision  string            `json:"alloy_revision,omitempty"`
	// Unmet lists the preconditions that did not hold (always empty for
	// evidence, which refuses to start).
	Unmet     []string          `json:"unmet_preconditions,omitempty"`
	Workloads []string          `json:"workloads"`
	Built     map[string]*Built `json:"builds"`
	Blocks    []Block           `json:"attempted_blocks"`
}

func (s *Session) save(path string) error {
	b, err := json.MarshalIndent(s, "", " ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(path+".tmp", append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

// buildEnv is the process environment with the manifest's build settings.
func buildEnv(m *Manifest) []string {
	env := scrubbed()
	for k, v := range m.Build.Env {
		env = append(env, k+"="+v)
	}
	return env
}

// scrubbed is the environment without the variables that change a run.
func scrubbed() []string {
	return slices.DeleteFunc(os.Environ(), func(e string) bool {
		k, _, _ := strings.Cut(e, "=")
		return slices.Contains([]string{"GOGC", "GOMEMLIMIT", "GODEBUG", "GOMAXPROCS"}, k)
	})
}

func configEnv(config string) []string {
	env := append(scrubbed(), "GOMAXPROCS=4")
	if config == "B" {
		env = append(env, "GOGC=200")
	}
	return env
}

func cpuList(cpus []int) string {
	var s []string
	for _, c := range cpus {
		s = append(s, strconv.Itoa(c))
	}
	return strings.Join(s, ",")
}

// execute runs one configuration of a workload, pinned when cpus is set.
func execute(config string, w Workload, b *Built, cpus []int) Run {
	bin, mode := b.Builds["A"].Binary, "stock"
	switch config {
	case "A'", "E":
		bin = b.Builds[config].Binary
	case "C":
		mode = "hand"
	}
	argv := []string{bin, "-mode=" + mode}
	if len(cpus) > 0 {
		argv = append([]string{"taskset", "-c", cpuList(cpus)}, argv...)
	}
	ctx, cancel := context.WithTimeout(context.Background(), runTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir, cmd.Env = b.Dir, configEnv(config)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	r := Run{Config: config}
	if err != nil {
		r.Error = fmt.Sprintf("%v: %s", err, stderr.String())
		if state := cmd.ProcessState; state != nil && ctx.Err() == nil {
			if ws, ok := state.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
				r.Signal = ws.Signal().String()
				if outside(ws.Signal()) {
					r.Signal = "outside: " + r.Signal
				}
			}
		}
		return r
	}
	var raw map[string]any
	if err := json.Unmarshal(out, &raw); err != nil {
		r.Error = "output is not JSON: " + err.Error()
		return r
	}
	r.Metrics = map[string]float64{}
	for k, v := range raw {
		if f, ok := v.(float64); ok {
			r.Metrics[k] = f
		}
	}
	r.Checksum, _ = raw["checksum"].(string)
	if r.Checksum != w.Checksum {
		r.Error = fmt.Sprintf("checksum %q, manifest %q", r.Checksum, w.Checksum)
	}
	return r
}

// outside reports a signal that another process sends, as opposed to one a
// program's own fault raises.
func outside(s syscall.Signal) bool {
	return s == syscall.SIGKILL || s == syscall.SIGTERM || s == syscall.SIGINT || s == syscall.SIGHUP || s == syscall.SIGQUIT
}

// suspended compares wall and monotonic time: the latter stops in suspend.
func suspended(start, end time.Time) bool {
	return end.Round(0).Sub(start.Round(0))-end.Sub(start) > 2*time.Second
}

// classify decides a block's status from its environment and run outcomes,
// never from timings. Any run error other than an outside signal is a
// correctness failure.
func classify(b *Block, suspend bool) {
	var env []string
	if b.Before.Throttle >= 0 && b.After.Throttle > b.Before.Throttle {
		env = append(env, "thermal throttle count increased")
	}
	if fmt.Sprint(b.Before.Governor) != fmt.Sprint(b.After.Governor) || b.Before.Turbo != b.After.Turbo {
		env = append(env, "governor or turbo state changed")
	}
	if b.After.SwapPages != b.Before.SwapPages {
		env = append(env, "swap activity")
	}
	if suspend {
		env = append(env, "machine suspended")
	}
	if b.UtilPost > maxUtilisation {
		env = append(env, fmt.Sprintf("intrusion: utilisation %.1f%% after the block", 100*b.UtilPost))
	}
	var failed []string
	for _, r := range b.Runs {
		if strings.HasPrefix(r.Signal, "outside: ") {
			env = append(env, r.Config+" killed by signal "+strings.TrimPrefix(r.Signal, "outside: "))
		} else if r.Error != "" {
			failed = append(failed, r.Config+": "+r.Error)
		}
	}
	switch {
	case len(failed) > 0:
		// A disturbance never excuses a wrong or failed run. The block is
		// not valid, so its timings are not used either way.
		b.Status, b.Causes = BlockCorrectness, append(failed, env...)
	case len(env) > 0:
		b.Status, b.Causes = BlockInvalid, env
	default:
		b.Status = BlockValid
	}
}

// preconditions lists what PROTOCOL.md requires and does not hold.
func preconditions(c Config, host hostinfo.FS, cpus []int, st hostinfo.State, m *Manifest) []string {
	var unmet []string
	bad := func(format string, a ...any) { unmet = append(unmet, fmt.Sprintf(format, a...)) }
	cores := map[string]bool{}
	for _, n := range cpus {
		cores[host.CoreKey(n)] = true
		if g := st.Governor[strconv.Itoa(n)]; g != "performance" {
			bad("cpu%d governor is %q, not performance", n, g)
		}
	}
	if len(cpus) != 4 || len(cores) != 4 {
		bad("need four distinct physical cores, have CPUs %v", cpus)
	}
	if st.Turbo != "disabled" {
		bad("turbo is %s", st.Turbo)
	}
	if st.ACPower == "offline" {
		bad("not on AC power")
	}
	if st.Load1 >= maxStartLoad {
		bad("1-minute load %.2f is not below %.1f", st.Load1, maxStartLoad)
	}
	for _, p := range others() {
		bad("build, test or agent process running: %s", p)
	}
	if _, err := exec.LookPath("taskset"); err != nil {
		bad("taskset not found")
	}
	if c.AlloyRevision == "" {
		bad("-alloy-revision not given")
	}
	if m.SHA256 != frozenManifestSHA256 {
		bad("manifest %s is not the frozen holdout v2 manifest", m.SHA256)
	}
	return unmet
}

// others names running build, test and agent processes.
func others() []string {
	var out []string
	procs, _ := filepath.Glob("/proc/[0-9]*/comm")
	for _, p := range procs {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		name := strings.TrimSpace(string(b))
		switch {
		case slices.Contains([]string{"go", "compile", "link", "vet", "gopls", "golife", "alloy", "claude", "make", "gcc", "cc1", "clang", "rustc", "cargo"}, name),
			strings.HasSuffix(name, ".test"):
			out = append(out, name)
		}
	}
	return out
}

func utilisation(host hostinfo.FS, window time.Duration) float64 {
	b0, t0 := host.CPUTimes()
	time.Sleep(window)
	b1, t1 := host.CPUTimes()
	if t1 <= t0 {
		return 0
	}
	return float64(b1-b0) / float64(t1-t0)
}

func git(dir string, args ...string) (string, error) {
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).Output()
	return strings.TrimSpace(string(out)), err
}

func revision(dir string) string {
	rev, err := git(dir, "rev-parse", "HEAD")
	if err != nil {
		return "unknown"
	}
	if st, _ := git(dir, "status", "--porcelain"); st != "" {
		rev += "-dirty"
	}
	return rev
}

// builtRevision is the commit the running binary was built from, as the go
// command stamped it.
func builtRevision(info *debug.BuildInfo, ok bool) string {
	var rev, dirty string
	if ok {
		for _, s := range info.Settings {
			switch {
			case s.Key == "vcs.revision":
				rev = s.Value
			case s.Key == "vcs.modified" && s.Value == "true":
				dirty = "-dirty"
			}
		}
	}
	if rev == "" {
		return "unstamped"
	}
	return rev + dirty
}

// checkAlloy requires a clean checkout at the pinned commit, which is on main.
func checkAlloy(dir, want string) error {
	if got := revision(dir); got != want {
		return fmt.Errorf("-alloy-dir is at %s, not the pinned %s (full hash, clean tree)", got, want)
	}
	if _, err := git(dir, "merge-base", "--is-ancestor", want, "origin/main"); err != nil {
		return fmt.Errorf("pinned revision %s is not on origin/main", want)
	}
	return nil
}

// RunSession builds once, runs the blocks and writes raw.json.
func RunSession(c Config, log io.Writer) (*Session, error) {
	m, err := LoadManifest(c.Manifest)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(c.Out); err == nil {
		return nil, fmt.Errorf("%s exists: raw data is never overwritten", c.Out)
	}
	blocks := sessionBlocks
	if c.DryRun {
		if blocks = c.Blocks; blocks <= 0 {
			blocks = 2
		}
	} else if c.Blocks != 0 {
		return nil, fmt.Errorf("-blocks is for dry runs: a session has exactly %d valid blocks", sessionBlocks)
	}
	var host hostinfo.FS
	cpus := c.CPUs
	if len(cpus) == 0 {
		cpus = host.PhysicalCores()
		cpus = cpus[:min(4, len(cpus))]
	}
	s := &Session{
		Evidence: !c.DryRun, Number: c.Number, Status: StatusRunning, Holdout: m.Holdout,
		ManifestSHA256: m.SHA256, Seed: c.Seed, TargetBlocks: blocks, Started: time.Now(),
		CPUs: cpus, Host: host.Static(), StartState: host.State(cpus),
		RunnerRevision: builtRevision(debug.ReadBuildInfo()), AlloyRevision: c.AlloyRevision,
		Built: map[string]*Built{},
	}
	s.Notice = "evidence session under PROTOCOL.md"
	if c.DryRun {
		s.Notice = "NOT EVIDENCE: dry run; preconditions, block count and validity waits are not those of PROTOCOL.md"
		fmt.Fprintln(log, s.Notice)
	}
	s.Unmet = preconditions(c, host, cpus, s.StartState, m)
	if corpus := revision(filepath.Dir(c.Manifest)); s.RunnerRevision != corpus || strings.HasSuffix(corpus, "-dirty") || corpus == "unknown" {
		s.Unmet = append(s.Unmet, fmt.Sprintf("the runner binary (%s) is not built from the clean corpus checkout (%s); use go build, not go run", s.RunnerRevision, corpus))
	}
	// Refuse before golife can see a holdout workload.
	if !c.DryRun {
		if len(s.Unmet) > 0 {
			return nil, fmt.Errorf("session cannot start:\n  %s", strings.Join(s.Unmet, "\n  "))
		}
		if err := checkAlloy(c.AlloyDir, c.AlloyRevision); err != nil {
			return nil, err
		}
	}
	env := buildEnv(m)
	goenv := exec.Command("go", "env", "-json")
	goenv.Env = env
	out, err := goenv.Output()
	if err != nil {
		return nil, fmt.Errorf("go env: %w", err)
	}
	if err := json.Unmarshal(out, &s.GoEnv); err != nil {
		return nil, err
	}
	root := c.Work
	if root == "" {
		if root, err = os.MkdirTemp("", "holdout-session-"); err != nil {
			return nil, err
		}
	}
	if root, err = filepath.Abs(root); err != nil {
		return nil, err
	}
	if root, err = filepath.EvalSymlinks(root); err != nil {
		return nil, err
	}
	if entries, err := os.ReadDir(root); err != nil || len(entries) != 0 {
		return nil, fmt.Errorf("-work %s must be an empty directory", root)
	}
	// A dry run never applies the transformer to the holdout.
	configs := []string{"A", "A'", "B", "C"}
	golife := ""
	if !(c.DryRun && m.Holdout == "v2") {
		configs = append(configs, "E")
		golife = filepath.Join(root, "golife")
		dir, err := filepath.Abs(c.AlloyDir)
		if err != nil {
			return nil, err
		}
		if _, err := goCommand(dir, env, "build", "-o", golife, "./cmd/golife"); err != nil {
			return nil, err
		}
	}
	fail := func(err error) (*Session, error) {
		s.Status, s.Reason = StatusVoid, err.Error()
		if serr := s.save(c.Out); serr != nil {
			return nil, serr
		}
		return s, nil
	}
	// The workloads' own tests read ../manifest.json.
	raw, err := os.ReadFile(c.Manifest)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(root, "manifest.json"), raw, 0o644); err != nil {
		return nil, err
	}
	failed := map[string]bool{}
	for _, w := range m.Workloads {
		s.Workloads = append(s.Workloads, w.Name)
		fmt.Fprintf(log, "building %s\n", w.Name)
		b, err := buildWorkload(c, m, w, root, golife, env)
		if err != nil {
			// Stock A cannot be built: not evaluable, not replaced.
			b = &Built{Correctness: []string{"not evaluable: " + err.Error()}}
		}
		s.Built[w.Name] = b
		failed[w.Name] = len(b.Builds) < 2
	}
	if err := s.save(c.Out); err != nil {
		return nil, err
	}
	pin := cpus
	if _, err := exec.LookPath("taskset"); err != nil || len(cpus) == 0 {
		pin = nil
	}
	runConfigs := func(w Workload) []string {
		if _, ok := s.Built[w.Name].Builds["E"]; !ok {
			return configs[:4]
		}
		return configs
	}
	for _, w := range m.Workloads { // unrecorded warm-up block
		if failed[w.Name] {
			continue
		}
		for _, cfg := range runConfigs(w) {
			if r := execute(cfg, w, s.Built[w.Name], pin); r.Error != "" && !strings.HasPrefix(r.Signal, "outside: ") {
				s.Built[w.Name].Correctness = append(s.Built[w.Name].Correctness, "warm-up block, "+cfg+": "+r.Error)
				failed[w.Name] = true
			}
		}
	}

	rng := rand.New(rand.NewPCG(c.Seed, uint64(c.Number)))
	var queue []Workload
	for range blocks {
		queue = append(queue, m.Workloads...)
	}
	replaced := map[string]int{}
	window, postWindow := utilisationWindow, utilisationWindow
	if c.DryRun {
		window, postWindow = 100*time.Millisecond, 100*time.Millisecond
	}
	for i := 0; i < len(queue); i++ {
		w := queue[i]
		if failed[w.Name] {
			continue
		}
		b := Block{Index: len(s.Blocks), Workload: w.Name}
		for deadline := time.Now().Add(idleTimeout); ; {
			b.UtilPre = utilisation(host, window)
			if c.DryRun || b.UtilPre < maxUtilisation {
				break
			}
			if time.Now().After(deadline) {
				return fail(fmt.Errorf("utilisation stayed above 5%% for %v", idleTimeout))
			}
		}
		cfgs := runConfigs(w)
		for _, j := range rng.Perm(len(cfgs)) {
			b.Order = append(b.Order, cfgs[j])
		}
		b.Before = host.State(cpus)
		b.Start = time.Now()
		for _, cfg := range b.Order {
			b.Runs = append(b.Runs, execute(cfg, w, s.Built[w.Name], pin))
		}
		suspend := suspended(b.Start, time.Now())
		b.After = host.State(cpus)
		b.UtilPost = utilisation(host, postWindow)
		if c.DryRun {
			post := b.UtilPost
			b.UtilPost = 0 // load does not invalidate a smoke block
			classify(&b, suspend)
			b.UtilPost = post
		} else {
			classify(&b, suspend)
		}
		s.Blocks = append(s.Blocks, b)
		fmt.Fprintf(log, "block %d %s: %s %s\n", b.Index, w.Name, b.Status, strings.Join(b.Causes, "; "))
		switch b.Status {
		case BlockCorrectness:
			failed[w.Name] = true
		case BlockInvalid:
			if replaced[w.Name]++; replaced[w.Name] > maxReplacements {
				return fail(fmt.Errorf("%s needed more than %d replacement blocks", w.Name, maxReplacements))
			}
			queue = append(queue, w)
		}
		if err := s.save(c.Out); err != nil {
			return nil, err
		}
	}
	s.Status = StatusComplete
	return s, s.save(c.Out)
}
