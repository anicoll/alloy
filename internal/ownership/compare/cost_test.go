package compare

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/anicoll/alloy/internal/slotgen"
)

// TestAnalysisCost measures analysis time and peak memory of golife binaries
// on the same inputs:
//
//	ALLOY_OWNERSHIP_BINS="before=/path/golife after=/path/golife" \
//	  go test ./internal/ownership/compare -run TestAnalysisCost -v -timeout 60m
//
// It runs "golife reuse" with every strategy, whose compile check is part of the
// figures, or the command in ALLOY_OWNERSHIP_COST_CMD ("slots" analyses only).
// "NAME+decisions=PATH" also writes the decision records. Each program is a
// separate process, one at a time, and the binaries take turns so that load on
// the machine hits both.
func TestAnalysisCost(t *testing.T) {
	spec := os.Getenv("ALLOY_OWNERSHIP_BINS")
	if spec == "" {
		t.Skip("set ALLOY_OWNERSHIP_BINS")
	}
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	type input struct{ dir, pattern string }
	inputs := map[string][]input{"cmd/demo": {{root, "./cmd/demo"}, {root, "./cmd/demo"}, {root, "./cmd/demo"}}}
	for _, dir := range fixtures(t) {
		pattern := "./..."
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err != nil {
			pattern = "."
		}
		inputs["fixtures"] = append(inputs["fixtures"], input{dir, pattern})
	}
	for _, b := range benches {
		inputs["bench"] = append(inputs["bench"], input{filepath.Join(root, b), "."})
	}
	type cost struct {
		cpu, worst time.Duration
		rss        int64
	}
	t.Setenv(slotgen.UnsafeEnv, "1") // slot reuse is switched off (docs/research/171)
	for _, name := range []string{"cmd/demo", "bench", "fixtures"} {
		costs := map[string]*cost{}
		for _, in := range inputs[name] {
			for _, bin := range strings.Fields(spec) {
				label, path, _ := strings.Cut(bin, "=")
				args := strings.Fields(os.Getenv("ALLOY_OWNERSHIP_COST_CMD"))
				if len(args) == 0 {
					args = []string{"reuse", "-growth", "-slots", "-typed", "-regions", "-stack-filter=false"}
				}
				if strings.Contains(label, "decisions") {
					args = append(args, "-decisions", os.DevNull)
				}
				cmd := exec.Command(path, append(args, "-dir", in.dir, in.pattern)...)
				// Some fixtures do not build; their analysis still counts.
				_ = cmd.Run()
				if cmd.ProcessState == nil {
					t.Fatalf("%s did not start", path)
				}
				c := costs[label]
				if c == nil {
					c = &cost{}
					costs[label] = c
				}
				cpu := cmd.ProcessState.UserTime() + cmd.ProcessState.SystemTime()
				c.cpu += cpu
				c.worst = max(c.worst, cpu)
				if ru, ok := cmd.ProcessState.SysUsage().(*syscall.Rusage); ok {
					c.rss = max(c.rss, int64(ru.Maxrss))
				}
			}
		}
		for _, bin := range strings.Fields(spec) {
			label, _, _ := strings.Cut(bin, "=")
			c, n := costs[label], len(inputs[name])
			t.Logf("%-9s %-16s %d runs: CPU mean %v, worst %v; peak memory %d MiB", name, label, n, (c.cpu / time.Duration(n)).Round(time.Millisecond), c.worst.Round(time.Millisecond), c.rss/1024)
		}
	}
}
