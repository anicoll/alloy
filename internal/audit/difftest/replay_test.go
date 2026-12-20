package difftest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

// ReplayRow is one corpus program's result under one golife binary.
type ReplayRow struct {
	Name       string `json:"name"`
	Sig        string `json:"sig"` // hash of every site's decision, release and verification status
	Sites      int    `json:"sites"`
	Candidates int    `json:"candidates"`
	Checked    int    `json:"model_checked"`
	ModelViol  int    `json:"model_violations"`
	Mismatch   bool   `json:"mismatch"`
	Err        string `json:"err,omitempty"`
}

func signature(sites []Site, mv int) string {
	var lines []string
	for _, s := range sites {
		rel := ""
		for _, r := range s.Releases {
			rel += filepath.Base(r.Position) + "/" + r.Kind + ";"
		}
		lines = append(lines, fmt.Sprintf("%s|%s|%s|%s", filepath.Base(s.Position), s.Decision, s.Verification, rel))
	}
	sort.Strings(lines)
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n") + fmt.Sprint(mv)))
	return hex.EncodeToString(sum[:6])
}

// TestReplayCorpus replays a stored corpus (directories with main.go and
// stock.txt) against the golife binary in GOLIFE_BIN. It is the "difftest"
// column of the mutation study. ALLOY_DIFFTEST_CORPUS selects the corpus,
// ALLOY_DIFFTEST_BASELINE an earlier jsonl whose unchanged signatures are
// not re-executed, ALLOY_DIFFTEST_REPLAY_OUT the result file.
func TestReplayCorpus(t *testing.T) {
	corpus := os.Getenv("ALLOY_DIFFTEST_CORPUS")
	if corpus == "" {
		t.Skip("set ALLOY_DIFFTEST_CORPUS")
	}
	base := map[string]ReplayRow{}
	if bp := os.Getenv("ALLOY_DIFFTEST_BASELINE"); bp != "" {
		if data, err := os.ReadFile(bp); err == nil {
			for _, l := range strings.Split(strings.TrimSpace(string(data)), "\n") {
				var r ReplayRow
				if json.Unmarshal([]byte(l), &r) == nil {
					base[r.Name] = r
				}
			}
		}
	}
	entries, _ := os.ReadDir(corpus)
	h := &Harness{Golife: golifeBin, Timeout: 10 * time.Second, Reps: 3, AllowExit: true}
	par := envInt("ALLOY_DIFFTEST_PAR", 3)
	jobs := make(chan string)
	var mu sync.Mutex
	var rows []ReplayRow
	var wg sync.WaitGroup
	root := t.TempDir()
	for w := 0; w < par; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for name := range jobs {
				row := ReplayRow{Name: name}
				dir := filepath.Join(corpus, name)
				srcB, _ := os.ReadFile(filepath.Join(dir, "main.go"))
				stockB, _ := os.ReadFile(filepath.Join(dir, "stock.txt"))
				work := filepath.Join(root, fmt.Sprintf("w%d-%s", w, name))
				ctx := context.Background()
				if err := WriteProgram(filepath.Join(work, "orig"), string(srcB)); err != nil {
					row.Err = err.Error()
				} else if sites, mv, err := h.AnalyseFull(ctx, filepath.Join(work, "orig")); err != nil {
					row.Err = err.Error()
				} else {
					row.Sites, row.ModelViol = len(sites), mv
					var rels []Rel
					for _, s := range sites {
						if s.Verification == "model_checked" {
							row.Checked++
						}
						if s.Decision == "candidate" {
							row.Candidates++
							if !byteStore(s) {
								continue
							}
							rels = append(rels, s.Releases...)
							if len(s.Releases) == 0 && s.Release != nil {
								rels = append(rels, *s.Release)
							}
						}
					}
					row.Sig = signature(sites, mv)
					if b, ok := base[name]; ok && b.Sig == row.Sig {
						row.Mismatch = b.Mismatch
					} else if len(rels) > 0 {
						psrc, _, n, err := Poison(string(srcB), "main.go", rels)
						if err == nil && n > 0 {
							out, err := h.buildRun(ctx, work, psrc, "poison")
							row.Mismatch = err == nil && out != string(stockB)
						}
					}
				}
				os.RemoveAll(work)
				mu.Lock()
				rows = append(rows, row)
				mu.Unlock()
			}
		}(w)
	}
	for _, e := range entries {
		if e.IsDir() {
			jobs <- e.Name()
		}
	}
	close(jobs)
	wg.Wait()
	sort.Slice(rows, func(i, j int) bool { return rows[i].Name < rows[j].Name })
	if out := os.Getenv("ALLOY_DIFFTEST_REPLAY_OUT"); out != "" {
		f, err := os.Create(out)
		if err == nil {
			enc := json.NewEncoder(f)
			for _, r := range rows {
				enc.Encode(r)
			}
			f.Close()
		}
	}
	var cand, mism int
	for _, r := range rows {
		cand += r.Candidates
		if r.Mismatch {
			mism++
		}
	}
	t.Logf("replayed=%d candidate-sites=%d programs-with-unsafe-decision=%d", len(rows), cand, mism)
}

// TestBuildCorpus stores generated programs with their stock output so a
// corpus can be replayed against mutated binaries without recompiling the
// originals. ALLOY_DIFFTEST_BUILD_CORPUS=dir, ALLOY_DIFFTEST_SEED, _N.
func TestBuildCorpus(t *testing.T) {
	dir := os.Getenv("ALLOY_DIFFTEST_BUILD_CORPUS")
	if dir == "" {
		t.Skip("set ALLOY_DIFFTEST_BUILD_CORPUS")
	}
	n := envInt("ALLOY_DIFFTEST_N", 60)
	seed0 := int64(envInt("ALLOY_DIFFTEST_SEED", 9001))
	h := &Harness{Golife: golifeBin, Timeout: 10 * time.Second, Reps: 3, AllowExit: true}
	par := envInt("ALLOY_DIFFTEST_PAR", 3)
	type job struct {
		seed    int64
		profile string
	}
	jobs := make(chan job)
	var wg sync.WaitGroup
	root := t.TempDir()
	for w := 0; w < par; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for j := range jobs {
				src := Generate(j.seed, j.profile).Render()
				work := filepath.Join(root, fmt.Sprintf("w%d-%d", w, j.seed))
				out, err := h.buildRun(context.Background(), work, src, "orig")
				os.RemoveAll(work)
				if err != nil || strings.HasPrefix(out, "NONDET") || (strings.Contains(out, "EXIT:") && !strings.HasPrefix(j.profile, "quiet-")) {
					continue
				}
				d := filepath.Join(dir, fmt.Sprintf("%s-%d", j.profile, j.seed))
				os.MkdirAll(d, 0o755)
				os.WriteFile(filepath.Join(d, "main.go"), []byte(src), 0o644)
				os.WriteFile(filepath.Join(d, "go.mod"), []byte("module gen\n\ngo 1.27\n"), 0o644)
				os.WriteFile(filepath.Join(d, "stock.txt"), []byte(out), 0o644)
			}
		}(w)
	}
	for i := 0; i < n; i++ {
		for _, p := range strings.Split(envStr("ALLOY_DIFFTEST_PROFILES", "simple,ambiguous,concurrent"), ",") {
			jobs <- job{seed0 + int64(i), p}
		}
	}
	close(jobs)
	wg.Wait()
}

func envStr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
