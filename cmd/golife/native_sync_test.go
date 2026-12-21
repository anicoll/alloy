package main

import (
	"fmt"
	"github.com/anicoll/alloy/internal/testexec"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func buildGolife(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "golife")
	if out, err := testexec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build golife: %v\n%s", err, out)
	}
	return bin
}

func runNative(t *testing.T, bin, dir string, env []string, extra ...string) string {
	t.Helper()
	args := append([]string{"run", "-shadow=native"}, extra...)
	args = append(args, "-dir", dir, ".")
	cmd := testexec.Command(bin, args...)
	cmd.Env = append(os.Environ(), env...)
	out, _ := cmd.CombinedOutput()
	return string(out)
}

// TestNativeSyncCleanFixtures: correctly synchronized programs must produce
// no violations under varied GOMAXPROCS, scheduling perturbation, channel
// capacity and buffer size. Buffered/unbuffered variants and randomised
// sizes are produced by rewriting the fixture source.
func TestNativeSyncCleanFixtures(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs instrumented programs")
	}
	bin := buildGolife(t)
	rng := rand.New(rand.NewSource(1))
	root := filepath.Join("..", "..", "testdata", "native_sync", "clean")
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		src, err := os.ReadFile(filepath.Join(root, e.Name(), "main.go"))
		if err != nil {
			t.Fatal(err)
		}
		for i, variant := range []struct {
			procs, chanCap int
			seed           int
		}{{1, 0, 0}, {2, 1, 7}, {4, 4, 13}, {8, 1, 21}} {
			code := string(src)
			size := 8 + rng.Intn(4096)
			code = strings.ReplaceAll(code, "make([]byte, 64)", fmt.Sprintf("make([]byte, %d)", size))
			code = strings.ReplaceAll(code, "make(chan struct{}, 1)", fmt.Sprintf("make(chan struct{}, %d)", max(variant.chanCap, 1)))
			if variant.chanCap == 0 {
				code = strings.ReplaceAll(code, "make(chan struct{}, 1)", "make(chan struct{})")
			}
			dir := t.TempDir()
			os.WriteFile(filepath.Join(dir, "main.go"), []byte(code), 0o644)
			os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module fx\n\ngo 1.21\n"), 0o644)
			env := []string{fmt.Sprintf("GOMAXPROCS=%d", variant.procs), fmt.Sprintf("ALLOY_PERTURB_SEED=%d", variant.seed)}
			t.Run(fmt.Sprintf("%s/%d", e.Name(), i), func(t *testing.T) {
				out := runNative(t, bin, dir, env)
				if strings.Contains(out, "LIFETIME VIOLATION") || !strings.Contains(out, "ALLOY EVENT") {
					t.Fatalf("expected a clean run, got:\n%s", out)
				}
			})
		}
	}
}

// TestNativeSyncSeededFixtures: seeded violations are detected under varied
// scheduling, with and without the race detector where it is supported.
func TestNativeSyncSeededFixtures(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs instrumented programs")
	}
	bin := buildGolife(t)
	want := map[string]string{
		"signal_before_access":         "use_after_free",
		"unjoined_descendant":          "use_after_free",
		"branch_release":               "use_after_free",
		"stale_generation":             "use_after_free",
		"incorrect_goroutine_transfer": "use_after_free",
		"missing_channel_sync":         "unsynchronized_release",
		"missing_alias_call":           "native shadow gap: ",
		"conditional_skipped":          "use_after_free",
		"abandoned_work":               "use_after_free",
		// Synchronization matrix adversarial controls.
		"close_before_access":           "use_after_free",
		"buffered_premature_release":    "use_after_free",
		"mutex_retained_after_unlock":   "use_after_free",
		"named_goroutine_early_release": "use_after_free",
	}
	raceOK := testexec.Command("go", "env", "CGO_ENABLED").Run() == nil
	for name, code := range want {
		dir := filepath.Join("..", "..", "testdata", "native_sync", "seeded", name)
		for _, procs := range stableProcs {
			for _, seed := range []int{0, 5} {
				env := []string{fmt.Sprintf("GOMAXPROCS=%d", procs), fmt.Sprintf("ALLOY_PERTURB_SEED=%d", seed)}
				t.Run(fmt.Sprintf("%s/P%d/s%d", name, procs, seed), func(t *testing.T) {
					out := runNative(t, bin, dir, env)
					if !strings.Contains(out, code) {
						t.Fatalf("expected %q, got:\n%s", code, out)
					}
				})
			}
		}
		if raceOK && name != "missing_channel_sync" {
			t.Run(name+"/race", func(t *testing.T) {
				out := runNative(t, bin, dir, nil, "-race")
				if strings.Contains(out, "build failed") {
					t.Skipf("race detector unavailable: %s", out)
				}
				if !strings.Contains(out, code) {
					t.Fatalf("expected %q under -race, got:\n%s", code, out)
				}
			})
		}
	}
}
