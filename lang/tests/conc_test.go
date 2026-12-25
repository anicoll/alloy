package tests

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

var concurrent = regexp.MustCompile(`\bgo\s+[\w.]+\(|\bgo (own )?func|\bparallel\(|\bgen\(|\bsync\.|\bchan\b|\bscope \{`)

// TestSchedules builds every corpus program that has tasks or generators with
// the thread sanitizer and runs it under several seeded schedules: each must
// print what it always prints, without a data race. ALLOY_SEEDS sets how many
// (default 3; the nightly run uses more).
func TestSchedules(t *testing.T) {
	if testing.Short() {
		t.Skip("short")
	}
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang is not installed")
	}
	seeds := 3
	if n, err := strconv.Atoi(os.Getenv("ALLOY_SEEDS")); err == nil {
		seeds = n
	}
	tmp := t.TempDir()
	alloyc := filepath.Join(tmp, "alloyc")
	build := exec.Command("go", "build", "-o", alloyc, "github.com/anicoll/alloy/lang/cmd/alloyc")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building alloyc: %v\n%s", err, out)
	}
	for _, src := range glob(t, "run/*.alloy") {
		text, err := os.ReadFile(src)
		if err != nil {
			t.Fatal(err)
		}
		// A seeded run's clock is virtual (CONCURRENCY.md), so elapsed time
		// reads as nothing.
		if _, ok := optional(base(src) + ".in"); ok || !concurrent.Match(text) || strings.Contains(string(text), "time.Since") {
			continue
		}
		t.Run(filepath.Base(base(src)), func(t *testing.T) {
			needs(t, text)
			t.Parallel()
			bin := filepath.Join(t.TempDir(), "prog")
			abs, err := filepath.Abs(src)
			if err != nil {
				t.Fatal(err)
			}
			if out, errs, code := command(".", "", 3*time.Minute, alloyc, "build", "--sanitize=thread", "-g", "-cpu", "baseline", "-o", bin, abs); code != 0 {
				t.Fatalf("building: %s%s", out, errs)
			}
			want, _ := optional(base(src) + ".out")
			code := 0
			if s, ok := optional(base(src) + ".code"); ok {
				code, _ = strconv.Atoi(strings.TrimSpace(s))
			}
			for seed := 1; seed <= seeds; seed++ {
				out, errs, got := command(t.TempDir(), "", 2*time.Minute, "env", "ALLOY_SCHED_SEED="+strconv.Itoa(seed), bin)
				if strings.Contains(errs, "ThreadSanitizer") {
					t.Fatalf("seed %d: %.3000s", seed, errs)
				}
				// Tasks that print may do so in any order; nothing else may differ.
				if got != code || sorted(out) != sorted(want) {
					t.Errorf("seed %d: exit %d, want %d; output:\n%s---\n%s\n%.1000s", seed, got, code, out, want, errs)
				}
			}
		})
	}
}

func sorted(s string) string {
	l := strings.SplitAfter(s, "\n")
	slices.Sort(l)
	return strings.Join(l, "")
}
