package tests

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"syscall"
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
	build := exec.Command("go", "build", "-o", alloyc, "github.com/anicoll/alloy/cmd/alloyc")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building alloyc: %v\n%s", err, out)
	}
	compile := func(name string, flags ...string) string {
		bin := filepath.Join(tmp, name)
		args := append([]string{"build", "-o", bin}, flags...)
		out, errs, code := command(".", "", time.Minute*2, alloyc, append(args, "sched/"+name+".alloy")...)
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
	// The thread sanitizer would run a signal's handler only at certain calls.
	// The thread that got it may be asleep for good, or its task may end first.
	t.Run("signal", func(t *testing.T) {
		if runtime.GOOS != "linux" {
			t.Skip("it still does there")
		}
		bin := compile("signal", "--sanitize=thread")
		for i := range 14 {
			t.Run(strconv.Itoa(i), func(t *testing.T) {
				t.Parallel()
				cmd := exec.Command(bin)
				cmd.Env = append(os.Environ(), "ALLOY_THREADS=2")
				if i >= 12 {
					cmd = exec.Command(bin, "compute")
					cmd.Env = append(os.Environ(), "ALLOY_THREADS=1")
				}
				out, err := cmd.StderrPipe()
				if err != nil {
					t.Fatal(err)
				}
				if err := cmd.Start(); err != nil {
					t.Fatal(err)
				}
				defer cmd.Wait()
				defer cmd.Process.Kill()
				limit := time.AfterFunc(20*time.Second, func() { cmd.Process.Kill() })
				defer limit.Stop()
				r := bufio.NewReader(out)
				if line, err := r.ReadString('\n'); line != "ready\n" {
					t.Fatal(line, err)
				}
				time.Sleep(100 * time.Millisecond) // for the threads to fall asleep
				if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
					t.Fatal(err)
				}
				if line, err := r.ReadString('\n'); line != "stopped\n" {
					t.Fatalf("the signal was not received: %q %v", line, err)
				}
			})
		}
	})
}
