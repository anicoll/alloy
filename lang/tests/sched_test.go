package tests

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// Scheduler behaviour that needs an environment variable per run: a seed
// replays a schedule, and one thread still gets timers and blocking reads.
func TestScheduler(t *testing.T) {
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang is not installed")
	}
	tmp := t.TempDir()
	alloyc := filepath.Join(tmp, "alloyc")
	build := exec.Command("go", "build", "-o", alloyc, "github.com/anicoll/alloy/lang/cmd/alloyc")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building alloyc: %v\n%s", err, out)
	}
	compile := func(name string) string {
		bin := filepath.Join(tmp, name)
		out, errs, code := command(".", "", time.Minute*2, alloyc, "build", "-o", bin, "sched/"+name+".alloy")
		if code != 0 {
			t.Fatalf("building %s: %s%s", name, out, errs)
		}
		return bin
	}
	run := func(bin string, env ...string) (string, string, int) {
		return command(".", "", time.Minute, "env", append(env, bin)...)
	}

	t.Run("seed", func(t *testing.T) {
		bin := compile("order")
		seen := map[string]bool{}
		for _, seed := range []string{"1", "2", "3", "4", "5", "6"} {
			first, errs, code := run(bin, "ALLOY_SCHED_SEED="+seed)
			if code != 0 {
				t.Fatalf("seed %s: exit %d: %s", seed, code, errs)
			}
			for range 3 {
				if again, _, _ := run(bin, "ALLOY_SCHED_SEED="+seed); again != first {
					t.Errorf("seed %s: two runs differ:\n%s---\n%s", seed, first, again)
				}
			}
			seen[first] = true
		}
		if len(seen) < 2 {
			t.Error("six seeds gave one schedule")
		}
	})
	t.Run("one thread", func(t *testing.T) {
		bin := compile("stall")
		want, err := os.ReadFile("sched/stall.out")
		if err != nil {
			t.Fatal(err)
		}
		for _, env := range []string{"ALLOY_THREADS=1", "ALLOY_THREADS=2", "ALLOY_SCHED_SEED=1"} {
			out, errs, code := run(bin, env)
			if code != 0 || out != string(want) {
				t.Errorf("%s: exit %d, output %q, stderr %q", env, code, out, errs)
			}
		}
	})
}
