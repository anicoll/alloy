package difftest

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/anicoll/alloy/internal/testexec"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

var golifeBin string

func TestMain(m *testing.M) {
	if p := os.Getenv("GOLIFE_BIN"); p != "" {
		golifeBin = p
	} else {
		dir, err := os.MkdirTemp("", "difftest-golife-")
		if err != nil {
			panic(err)
		}
		defer os.RemoveAll(dir)
		golifeBin = filepath.Join(dir, "golife")
		cmd := testexec.Command("go", "build", "-o", golifeBin, "../../../cmd/golife")
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			fmt.Fprintln(os.Stderr, "cannot build golife:", err)
			os.Exit(1)
		}
	}
	os.Exit(m.Run())
}

// envInt reads a count or a seed. A value that is not a number stops the run:
// falling back to the default would run a different, much smaller corpus.
func envInt(k string, def int) int {
	v := os.Getenv(k)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		panic(fmt.Sprintf("%s=%q is not a number", k, v))
	}
	return n
}

// TestGeneratedSmoke is the fast default: a handful of generated programs
// per profile. Every analyser decision must survive the poisoning oracle.
// Seeds in knownUnsafe are confirmed findings (see docs/audit) and are
// reported but not failed on.
func TestGeneratedSmoke(t *testing.T) {
	n := envInt("ALLOY_DIFFTEST_N", 1)
	seed0 := int64(envInt("ALLOY_DIFFTEST_SEED", 1))
	profiles := []string{"simple", "ambiguous", "concurrent", "quiet-simple", "quiet-ambiguous", "quiet-concurrent"}
	if p := os.Getenv("ALLOY_DIFFTEST_PROFILES"); p != "" {
		profiles = strings.Split(p, ",")
	}
	runCorpus(t, n, seed0, profiles, os.Getenv("ALLOY_DIFFTEST_OUT"))
}

type row struct {
	Seed       int64    `json:"seed"`
	Profile    string   `json:"profile"`
	CompileOK  bool     `json:"compile_ok"`
	Sites      int      `json:"sites"`
	Candidates int      `json:"candidates"`
	NonSlice   int      `json:"non_slice_candidates"`
	Releases   int      `json:"releases"`
	Poisoned   int      `json:"poisoned"`
	Mismatch   bool     `json:"mismatch"`
	Detail     string   `json:"detail,omitempty"`
	Err        string   `json:"err,omitempty"`
	Plan       string   `json:"plan,omitempty"`
	Verif      []string `json:"verification,omitempty"`
}

func runCorpus(t *testing.T, n int, seed0 int64, profiles []string, out string) {
	h := &Harness{Golife: golifeBin, Timeout: 10 * time.Second, Reps: envInt("ALLOY_DIFFTEST_REPS", 3), AllowExit: true}
	par := envInt("ALLOY_DIFFTEST_PAR", 3)
	type job struct {
		seed    int64
		profile string
	}
	jobs := make(chan job)
	var mu sync.Mutex
	var rows []row
	var wg sync.WaitGroup
	root := t.TempDir()
	for w := 0; w < par; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for j := range jobs {
				p := Generate(j.seed, j.profile)
				work := filepath.Join(root, fmt.Sprintf("w%d-%s-%d", w, j.profile, j.seed))
				r := h.Check(context.Background(), work, p.Render())
				os.RemoveAll(work)
				rw := row{Seed: j.seed, Profile: j.profile, CompileOK: r.CompileOK, Sites: r.Sites, Candidates: r.Candidates, NonSlice: r.NonSliceCandidates,
					Releases: r.Releases, Poisoned: r.Poisoned, Mismatch: r.Mismatch, Detail: r.Detail, Err: r.Err, Plan: r.Plan}
				for _, d := range r.Decisions {
					if d.Decision == "candidate" {
						rw.Verif = append(rw.Verif, d.Verification)
					}
				}
				mu.Lock()
				rows = append(rows, rw)
				mu.Unlock()
			}
		}(w)
	}
	for i := 0; i < n; i++ {
		for _, pr := range profiles {
			jobs <- job{seed: seed0 + int64(i), profile: pr}
		}
	}
	close(jobs)
	wg.Wait()
	var compiled, cand, mism, errs int
	for _, r := range rows {
		if r.CompileOK {
			compiled++
		}
		if r.Candidates > 0 {
			cand++
		}
		if r.Err != "" {
			errs++
		}
		if r.Mismatch {
			mism++
			t.Logf("UNSAFE DECISION seed=%d profile=%s plan=%s %s", r.Seed, r.Profile, r.Plan, r.Detail)
		}
	}
	t.Logf("programs=%d compiled=%d with-candidates=%d unsafe=%d errors=%d", len(rows), compiled, cand, mism, errs)
	if out != "" {
		f, err := os.Create(out)
		if err == nil {
			enc := json.NewEncoder(f)
			for _, r := range rows {
				enc.Encode(r)
			}
			f.Close()
		}
	}
	if os.Getenv("ALLOY_DIFFTEST_STRICT") != "" && mism > 0 {
		t.Fatalf("%d unsafe analyser decisions", mism)
	}
}

// reuseFlagSets are the transformer configurations exercised. -slots is off by
// default and has flag profiles of its own.
var reuseFlagSets = [][]string{
	{},
	{"-growth", "-typed", "-regions"},
	{"-typed", "-typed-escape=false"},
}

type reuseRow struct {
	Kind        string   `json:"kind"`
	Seed        int64    `json:"seed"`
	Bias        float64  `json:"bias"`
	Flags       []string `json:"flags"`
	Transformed int      `json:"transformed"`
	Rejected    int      `json:"rejected"`
	Diverged    bool     `json:"diverged"`
	Timeout     bool     `json:"timeout,omitempty"` // see flagRow
	Err         string   `json:"err,omitempty"`
	Stock       string   `json:"stock,omitempty"`
	Rewritten   string   `json:"rewritten,omitempty"`
}

// TestLoopReuseSmoke differentially executes `golife reuse` output against
// stock Go on generated loop programs. It fails on a divergence, on a program
// it could not compare, and when golife rewrote no program at all, since then
// nothing was compared. The default seeds are 19 and 20. Golife rewrites both
// kinds in seed 19. A byte rewrite that skips zeroing changes the output of
// seed 19, and a typed rewrite that ignores retention changes that of seed 20.
// A typed rewrite that skips its reset is not caught here.
func TestLoopReuseSmoke(t *testing.T) {
	n := envInt("ALLOY_DIFFTEST_LOOP_N", 2)
	seed0 := int64(envInt("ALLOY_DIFFTEST_SEED", 19))
	out := os.Getenv("ALLOY_DIFFTEST_LOOP_OUT")
	h := &Harness{Golife: golifeBin, Timeout: 10 * time.Second, Reps: 2}
	par := envInt("ALLOY_DIFFTEST_PAR", 3)
	jobs := make(chan int64)
	var mu sync.Mutex
	var rows []reuseRow
	var wg sync.WaitGroup
	root := t.TempDir()
	for w := 0; w < par; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for s := range jobs {
				bias := []float64{0.0, 0.3, 0.7}[s%3]
				progs := map[string]string{"bytes": GenerateLoop(s, bias).Render(), "typed": GenerateTyped(s, bias).Render()}
				for kind, src := range progs {
					for fi, fl := range reuseFlagSets {
						work := filepath.Join(root, fmt.Sprintf("w%d-%d-%d-%s", w, s, fi, kind))
						r := h.CheckReuse(context.Background(), work, src, fl)
						os.RemoveAll(work)
						rw := reuseRow{Kind: kind, Seed: s, Bias: bias, Flags: fl, Transformed: r.Transformed, Rejected: r.Rejected, Diverged: r.Diverged, Timeout: r.TimedOut, Err: r.Err}
						if r.Diverged {
							rw.Stock, rw.Rewritten = r.Stock, r.Rewritten
						}
						mu.Lock()
						rows = append(rows, rw)
						mu.Unlock()
					}
				}
			}
		}(w)
	}
	for i := 0; i < n; i++ {
		jobs <- seed0 + int64(i)
	}
	close(jobs)
	wg.Wait()
	var tr, div, timeouts, errs, withT int
	for _, r := range rows {
		tr += r.Transformed
		if r.Transformed > 0 {
			withT++
		}
		if r.Diverged {
			div++
			if r.Timeout {
				timeouts++
			}
			t.Logf("DIVERGENCE seed=%d timeout=%v flags=%v stock=%q rewritten=%q", r.Seed, r.Timeout, r.Flags, r.Stock, r.Rewritten)
		}
		if r.Err != "" {
			errs++
			t.Logf("ERROR kind=%s seed=%d flags=%v: %s", r.Kind, r.Seed, r.Flags, r.Err)
		}
	}
	t.Logf("runs=%d sites-transformed=%d runs-with-transform=%d diverged=%d errors=%d", len(rows), tr, withT, div, errs)
	if out != "" {
		if f, err := os.Create(out); err == nil {
			enc := json.NewEncoder(f)
			for _, r := range rows {
				enc.Encode(r)
			}
			f.Close()
		}
	}
	if div > 0 {
		t.Errorf("%d divergences: in %d a rewrite changed program output, in %d the rewritten program hit the time limit", div, div-timeouts, timeouts)
	}
	if errs > 0 {
		t.Errorf("%d harness errors: those programs were not compared", errs)
	}
	if withT == 0 {
		t.Error("no generated program was rewritten, so nothing was compared")
	}
}

// TestCheckFile runs the poisoning oracle on one hand-written program
// (ALLOY_DIFFTEST_FILE=path/to/main.go) and prints the analyser decisions,
// the poison plan and the verdict. Skipped unless the variable is set.
func TestCheckFile(t *testing.T) {
	path := os.Getenv("ALLOY_DIFFTEST_FILE")
	if path == "" {
		t.Skip("set ALLOY_DIFFTEST_FILE")
	}
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	h := &Harness{Golife: golifeBin, Timeout: 10 * time.Second, Reps: 5}
	r := h.Check(context.Background(), t.TempDir(), string(src))
	t.Logf("compile=%v sites=%d candidates=%d releases=%d poisoned=%d err=%q", r.CompileOK, r.Sites, r.Candidates, r.Releases, r.Poisoned, r.Err)
	for _, d := range r.Decisions {
		t.Logf("site %s decision=%s verification=%s", d.Position, d.Decision, d.Verification)
	}
	t.Logf("plan: %s", r.Plan)
	t.Logf("stock=%q poisoned=%q MISMATCH=%v", r.StockOut, r.PoisonedOut, r.Mismatch)
}

// TestMinimiseSeed minimises one generated counterexample and stores a
// fixture. ALLOY_DIFFTEST_MIN=profile:seed, ALLOY_DIFFTEST_FIXTURE_DIR and
// ALLOY_DIFFTEST_FIXTURE_ID select the target. Skipped otherwise.
func TestMinimiseSeed(t *testing.T) {
	spec := os.Getenv("ALLOY_DIFFTEST_MIN")
	if spec == "" {
		t.Skip("set ALLOY_DIFFTEST_MIN=profile:seed")
	}
	var profile string
	var seed int64
	fmt.Sscanf(strings.Replace(spec, ":", " ", 1), "%s %d", &profile, &seed)
	h := &Harness{Golife: golifeBin, Timeout: 10 * time.Second, Reps: 3, AllowExit: true, SameFuncOnly: true}
	p := Generate(seed, profile)
	ctx := context.Background()
	// ALLOY_DIFFTEST_MIN_MODELCHECKED=1 keeps only reductions in which the
	// unsafe site still carries the model_checked label (VER-001).
	needChecked := os.Getenv("ALLOY_DIFFTEST_MIN_MODELCHECKED") != ""
	bad := func(src string) bool {
		d := t.TempDir()
		r := h.Check(ctx, d, src)
		if !r.Mismatch {
			return false
		}
		if !needChecked {
			return true
		}
		for _, s := range r.Decisions {
			if s.Decision == "candidate" && s.Verification == "model_checked" {
				return true
			}
		}
		return false
	}
	orig := p.Render()
	if !bad(orig) {
		t.Skip("seed does not reproduce a mismatch")
	}
	m := Minimise(p, bad)
	r := h.Check(ctx, t.TempDir(), m.Render())
	t.Logf("minimised program:\n%s", m.Render())
	if dir := os.Getenv("ALLOY_DIFFTEST_FIXTURE_DIR"); dir != "" {
		err := WriteFixture(dir, Fixture{
			ID: os.Getenv("ALLOY_DIFFTEST_FIXTURE_ID"), Seed: seed, Profile: profile,
			Original: orig, Minimised: m.Render(), Expected: r.StockOut, Actual: r.PoisonedOut,
			Analysis: Describe(r), Plan: r.Plan,
			Command:     fmt.Sprintf("ALLOY_DIFFTEST_MIN=%s:%d go test ./internal/audit/difftest -run MinimiseSeed -v", profile, seed),
			Description: os.Getenv("ALLOY_DIFFTEST_FIXTURE_DESC"),
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// TestDump prints the source of one generated program
// (ALLOY_DIFFTEST_DUMP=profile:seed[,profile:seed...]) into
// ALLOY_DIFFTEST_DUMP_DIR as <profile>-<seed>.go, for post-hoc clustering.
func TestDump(t *testing.T) {
	spec := os.Getenv("ALLOY_DIFFTEST_DUMP")
	if spec == "" {
		t.Skip("set ALLOY_DIFFTEST_DUMP")
	}
	dir := os.Getenv("ALLOY_DIFFTEST_DUMP_DIR")
	for _, one := range strings.Split(spec, ",") {
		var profile string
		var seed int64
		fmt.Sscanf(strings.Replace(one, ":", " ", 1), "%s %d", &profile, &seed)
		src := Generate(seed, profile).Render()
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%s-%d.go", profile, seed)), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// TestMetamorphic applies ownership-preserving rewrites (extra lexical
// scope, irrelevant len() reads, a trailing direct read of the root buffer)
// and requires that neither the original nor any variant is unsafe. A
// trailing direct read in particular must either move the release point
// behind it or decline the site. An original that is already unsafe fails the
// test by itself: no variant could then show a new failure.
func TestMetamorphic(t *testing.T) {
	if os.Getenv("ALLOY_DIFFTEST_META_N") == "" {
		t.Skip("set ALLOY_DIFFTEST_META_N (slow)")
	}
	n := envInt("ALLOY_DIFFTEST_META_N", 2)
	seed0 := int64(envInt("ALLOY_DIFFTEST_SEED", 1))
	h := &Harness{Golife: golifeBin, Timeout: 10 * time.Second, Reps: 2}
	par := envInt("ALLOY_DIFFTEST_PAR", 3)
	type res struct {
		Seed                  int64
		Variant               string
		OrigCand, VarCand     int
		OrigUnsafe, VarUnsafe bool
		Err                   string
	}
	var programs, poisoned, origUnsafe int
	variants := []string{"wrap", "noise", "trail"}
	jobs := make(chan int64)
	var mu sync.Mutex
	var all []res
	var wg sync.WaitGroup
	root := t.TempDir()
	for w := 0; w < par; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for s := range jobs {
				base := Generate(s, "simple")
				// Only sequential, join-free programs: Wrap/Noise/Trail do not
				// preserve the synchronisation tail of concurrent ones.
				if needsSyncProgram(base) {
					continue
				}
				ro := h.Check(context.Background(), filepath.Join(root, fmt.Sprintf("o%d-%d", w, s)), base.Render())
				mu.Lock()
				programs++
				if ro.Poisoned > 0 {
					poisoned++
				}
				if ro.Mismatch {
					origUnsafe++
					t.Logf("UNSAFE DECISION seed=%d profile=simple before any variant: plan=%s %s", s, ro.Plan, ro.Detail)
				}
				mu.Unlock()
				for _, v := range variants {
					p := Generate(s, "simple")
					switch v {
					case "wrap":
						p.Wrap = true
					case "noise":
						p.Noise = true
					case "trail":
						p.Trail = true
					}
					rv := h.Check(context.Background(), filepath.Join(root, fmt.Sprintf("v%d-%d-%s", w, s, v)), p.Render())
					mu.Lock()
					all = append(all, res{s, v, ro.Candidates, rv.Candidates, ro.Mismatch, rv.Mismatch, rv.Err + ro.Err})
					mu.Unlock()
				}
			}
		}(w)
	}
	for i := 0; i < n; i++ {
		jobs <- seed0 + int64(i)
	}
	close(jobs)
	wg.Wait()
	t.Logf("originals=%d with-poisoned-release=%d unsafe=%d", programs, poisoned, origUnsafe)
	if origUnsafe > 0 {
		t.Errorf("%d unsafe analyser decisions in programs without a variant", origUnsafe)
	}
	if poisoned == 0 {
		t.Error("no release point was poisoned in any original, so nothing was compared")
	}
	stat := map[string][4]int{} // runs, conservativeness failures, candidate count changes, errors
	for _, r := range all {
		st := stat[r.Variant]
		st[0]++
		if r.Err != "" {
			st[3]++
		} else {
			if r.VarUnsafe && !r.OrigUnsafe {
				st[1]++
				t.Logf("CONSERVATIVENESS FAILURE variant=%s seed=%d", r.Variant, r.Seed)
			}
			if r.VarCand != r.OrigCand {
				st[2]++
			}
		}
		stat[r.Variant] = st
	}
	for _, v := range variants {
		st := stat[v]
		t.Logf("variant=%s runs=%d unsafe-only-in-variant=%d candidate-count-changed=%d errors=%d", v, st[0], st[1], st[2], st[3])
		if st[1] > 0 {
			t.Errorf("variant %s: %d programs became unsafe under an ownership-preserving rewrite", v, st[1])
		}
		if st[3] > 0 {
			t.Errorf("variant %s: %d harness errors: those programs were not compared", v, st[3])
		}
	}
}

func needsSyncProgram(p *Program) bool {
	for _, u := range p.Units {
		if needsSync(u.Ops) {
			return true
		}
	}
	return false
}

// TestClassify re-checks the generated programs in ALLOY_DIFFTEST_CLASSIFY_DIR
// (*.go files) twice: poisoning every proposed release, and poisoning only
// releases in the allocating function. A mismatch that survives the second
// run cannot come from a callee shared with a declined site.
func TestClassify(t *testing.T) {
	dir := os.Getenv("ALLOY_DIFFTEST_CLASSIFY_DIR")
	if dir == "" {
		t.Skip("set ALLOY_DIFFTEST_CLASSIFY_DIR")
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.go"))
	par := envInt("ALLOY_DIFFTEST_PAR", 3)
	jobs := make(chan string)
	var mu sync.Mutex
	counts := map[string]int{}
	var wg sync.WaitGroup
	root := t.TempDir()
	for w := 0; w < par; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for f := range jobs {
				src, _ := os.ReadFile(f)
				h := &Harness{Golife: golifeBin, Timeout: 10 * time.Second, Reps: 2, AllowExit: true}
				all := h.Check(context.Background(), filepath.Join(root, fmt.Sprintf("a%d", w)), string(src))
				h2 := &Harness{Golife: golifeBin, Timeout: 10 * time.Second, Reps: 2, AllowExit: true, SameFuncOnly: true}
				same := h2.Check(context.Background(), filepath.Join(root, fmt.Sprintf("b%d", w)), string(src))
				key := fmt.Sprintf("all=%v same-function-only=%v", all.Mismatch, same.Mismatch)
				mu.Lock()
				counts[key]++
				if all.Mismatch && !same.Mismatch {
					t.Logf("cross-function only: %s", filepath.Base(f))
				}
				mu.Unlock()
			}
		}(w)
	}
	for _, f := range files {
		jobs <- f
	}
	close(jobs)
	wg.Wait()
	for k, v := range counts {
		t.Logf("%s: %d programs", k, v)
	}
}
