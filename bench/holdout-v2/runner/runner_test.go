package main

import (
	"io"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"time"

	"golang.org/x/mod/sumdb/dirhash"

	"github.com/anicoll/alloy/bench/internal/hostinfo"
)

// The whole pipeline, golife included, on the synthetic workload.
func TestDryRunSynthetic(t *testing.T) {
	if testing.Short() {
		t.Skip("builds golife and the workload")
	}
	c := Config{
		Manifest: "testdata/synthetic/manifest.json", Harness: "../harness",
		Out: filepath.Join(t.TempDir(), "raw.json"), Work: t.TempDir(),
		AlloyDir: "../../..", Number: 1, Seed: 7, Blocks: 2, DryRun: true,
	}
	s, err := RunSession(c, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	b := s.Built["synthetic"]
	if s.Evidence || s.Status != StatusComplete || len(b.Correctness) != 0 || len(b.Rewritten) == 0 {
		t.Fatalf("evidence=%v status=%s %s correctness=%v rewritten=%v", s.Evidence, s.Status, s.Reason, b.Correctness, b.Rewritten)
	}
	if b.Builds["A"].SHA256 == b.Builds["E"].SHA256 {
		t.Error("E is the stock binary")
	}
	if len(s.Blocks) != 2 || s.GoEnv["GOVERSION"] == "" || s.Host.CPUModel == "" || s.Host.Kernel == "" || len(s.StartState.Governor) == 0 {
		t.Fatalf("raw data incomplete: %d blocks, host %+v", len(s.Blocks), s.Host)
	}
	for _, blk := range s.Blocks {
		if blk.Status != BlockValid || len(blk.Runs) != 5 {
			t.Errorf("block %+v", blk)
		}
	}
	a := Analyse([]*Session{s})
	if a.Verdict != VerdictNone || a.Evidence || a.Workloads[0].Passes {
		t.Errorf("a dry run gave a verdict: %+v", a)
	}
	if a.Workloads[0].Sessions[0].Adjusted["cpu_ns_per_op"].Interval == nil {
		t.Error("no interval")
	}
	if _, err := RunSession(c, io.Discard); err == nil {
		t.Error("raw data was overwritten")
	}
}

// An evidence session on an unfit machine or manifest must stop before
// anything is built.
func TestEvidenceRefusesToStart(t *testing.T) {
	work := t.TempDir()
	_, err := RunSession(Config{
		Manifest: "testdata/synthetic/manifest.json", Harness: "../harness",
		Out: filepath.Join(t.TempDir(), "raw.json"), Work: work, Number: 1,
	}, io.Discard)
	if entries, _ := os.ReadDir(work); err == nil || len(entries) != 0 {
		t.Fatalf("err=%v, %d entries built", err, len(entries))
	}
}

func block() *Block {
	st := hostinfo.State{Governor: map[string]string{"0": "performance"}, Turbo: "disabled", Throttle: 3}
	return &Block{Before: st, After: st, Runs: []Run{{Config: "A"}}}
}

func TestClassify(t *testing.T) {
	for name, tc := range map[string]struct {
		change  func(*Block)
		suspend bool
		want    string
	}{
		"clean":    {func(*Block) {}, false, BlockValid},
		"throttle": {func(b *Block) { b.After.Throttle++ }, false, BlockInvalid},
		"governor": {func(b *Block) { b.After.Governor = map[string]string{"0": "powersave"} }, false, BlockInvalid},
		"turbo":    {func(b *Block) { b.After.Turbo = "enabled" }, false, BlockInvalid},
		"swap":     {func(b *Block) { b.After.SwapPages++ }, false, BlockInvalid},
		"suspend":  {func(*Block) {}, true, BlockInvalid},
		"intruder": {func(b *Block) { b.UtilPost = 0.06 }, false, BlockInvalid},
		"killed":   {func(b *Block) { b.Runs[0] = Run{Config: "E", Error: "x", Signal: "outside: killed"} }, false, BlockInvalid},
		"segfault": {func(b *Block) { b.Runs[0] = Run{Config: "E", Error: "x", Signal: "segmentation fault"} }, false, BlockCorrectness},
		"checksum": {func(b *Block) { b.Runs[0].Error = "checksum" }, false, BlockCorrectness},
	} {
		b := block()
		tc.change(b)
		classify(b, tc.suspend)
		if b.Status != tc.want {
			t.Errorf("%s: %s %v, want %s", name, b.Status, b.Causes, tc.want)
		}
	}
	if outside(syscall.SIGSEGV) || !outside(syscall.SIGKILL) {
		t.Error("signal origin")
	}
	now := time.Now()
	if suspended(now, now.Add(time.Minute)) {
		t.Error("monotonic and wall time agree: not a suspend")
	}
}

// fake is a session with constant per-configuration metrics plus a small
// alternation, so that intervals have a width.
func fake(n int, boot string, cpu, rss, p99 float64) *Session {
	s := &Session{Evidence: true, Number: n, Status: StatusComplete, Holdout: "v2", TargetBlocks: 20,
		Workloads: []string{"w1", "w2"}, Built: map[string]*Built{}}
	s.Host.BootID = boot
	for _, w := range s.Workloads {
		for i := range 20 {
			j := 1 + 0.001*float64(i%2)
			m := func(c, r, p, bytes float64) map[string]float64 {
				return map[string]float64{"cpu_ns_per_op": c, "peak_rss_bytes": r, "p99_ns": p, "bytes_per_op": bytes}
			}
			s.Blocks = append(s.Blocks, Block{Workload: w, Status: BlockValid, Runs: []Run{
				{Config: "A", Metrics: m(100, 1000, 10, 500)},
				{Config: "A'", Metrics: m(110, 1000, 10, 500)},
				{Config: "E", Metrics: m(cpu*j, rss*j, p99*j, 200)},
			}})
		}
	}
	return s
}

// E/A is 0.95 but E/A' is 95/110 = 0.864: the adjusted ratio decides.
func TestPassRule(t *testing.T) {
	a := Analyse([]*Session{fake(1, "a", 95, 1000, 10), fake(2, "b", 95, 1000, 10)})
	if a.Verdict != VerdictContinue || !a.Workloads[0].Passes {
		t.Fatalf("%+v", a)
	}
	ws := a.Workloads[0].Sessions[0]
	if got := *ws.EliminatedBytesPerOp; got != 300 {
		t.Errorf("eliminated %v", got)
	}
	if !slices.Contains(ws.LayoutSensitive, "cpu_ns_per_op") {
		t.Errorf("A'/A = 1.10 not flagged: %v", ws.LayoutSensitive)
	}
	for name, s := range map[string][]*Session{
		"one session fails": {fake(1, "a", 95, 1000, 10), fake(2, "b", 100, 1000, 10)},
		"p99 regression":    {fake(1, "a", 95, 1000, 11), fake(2, "b", 95, 1000, 10)},
		"split metrics":     {fake(1, "a", 95, 1000, 10), fake(2, "b", 110, 700, 10)},
		"neither clears it": {fake(1, "a", 105, 850, 10), fake(2, "b", 105, 850, 10)},
	} {
		if a := Analyse(s); a.Verdict != VerdictReconsider {
			t.Errorf("%s: %s %v", name, a.Verdict, a.Workloads[0].Why)
		}
	}
	if a := Analyse([]*Session{fake(1, "a", 110, 700, 10), fake(2, "b", 110, 700, 10)}); a.Verdict != VerdictContinue {
		t.Errorf("peak RSS alone must pass: %v", a.Workloads[0].Why)
	}
	bad := fake(2, "b", 95, 1000, 10)
	bad.Built["w1"] = &Built{Correctness: []string{"E does not build"}}
	if a := Analyse([]*Session{fake(1, "a", 95, 1000, 10), bad}); a.Workloads[0].Passes || a.Verdict != VerdictReconsider {
		t.Errorf("correctness failure: %+v", a)
	}
	if a := Analyse([]*Session{fake(1, "a", 95, 1000, 10), fake(2, "a", 95, 1000, 10)}); a.Verdict != VerdictNone {
		t.Errorf("no reboot: %s", a.Verdict)
	}
}

func TestCheckSum(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte("package a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := Module{Module: "example.com/a", Version: "v1.0.0"}
	sum, err := dirhash.HashDir(dir, m.Module+"@"+m.Version, dirhash.Hash1)
	if err != nil {
		t.Fatal(err)
	}
	m.GoSum = sum
	if err := checkSum(dir, m); err != nil {
		t.Fatal(err)
	}
	m.GoSum = "h1:wrong"
	if checkSum(dir, m) == nil {
		t.Error("wrong hash accepted")
	}
}

// An overlay that breaks an upstream test is reported.
func TestUpstreamTests(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	write := func(name, src string) string {
		p := filepath.Join(root, name)
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	write("go.mod", "module example.com/u\n\ngo 1.27\n")
	code := write("u.go", "package u\n\nfunc F() int { return 1 }\n")
	write("u_test.go", "package u\n\nimport \"testing\"\n\nfunc TestF(t *testing.T) {\n\tif F() != 1 {\n\t\tt.Fatal(F())\n\t}\n}\n")
	broken := write("_broken.go", "package u\n\nfunc F() int { return 2 }\n")
	overlay := filepath.Join(root, "overlay.json")
	if err := writeOverlayFile(overlay, map[string]string{code: broken}); err != nil {
		t.Fatal(err)
	}
	got := upstreamTests(os.Environ(), map[string]string{"example.com/u": root}, overlay, []string{code})
	if !slices.Contains(got, "upstream test passes under A but not under E: example.com/u.TestF") {
		t.Errorf("failures: %v", got)
	}
}
