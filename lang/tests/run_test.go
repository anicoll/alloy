// Package tests runs the corpus:
//
//	tests/run/X.alloy   compiled and run; X.out is the expected standard
//	                    output, X.code the exit status (default 0), X.in the
//	                    input, X.err text that standard error must contain
//	tests/fail/X.alloy  must be rejected with the message in its first line:
//	                    // error: text
//	../examples/X       like tests/run, when X has a .out file beside it
//
// Environment: ALLOY_OPT=0..3 sets the optimisation level,
// ALLOY_MEMCHECK=valgrind runs programs under valgrind and fails on bad
// accesses and leaks. Programs that start tasks are run without it, because
// valgrind doesn't know the runtime's coroutine stacks.
// ALLOY_SANITIZE=1 builds with alloyc --sanitize: every program, with tasks or
// not, must be free of bad accesses, double frees and leaks.
// ALLOY_SANITIZE=thread looks for data races instead.
package tests

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestCorpus(t *testing.T) {
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang is not installed: the corpus needs it to link programs")
	}
	tmp := t.TempDir()
	alloyc := filepath.Join(tmp, "alloyc")
	build := exec.Command("go", "build", "-o", alloyc, "github.com/anicoll/alloy/lang/cmd/alloyc")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building alloyc: %v\n%s", err, out)
	}

	t.Run("run", func(t *testing.T) {
		for _, src := range glob(t, "run/*.alloy") {
			runCase(t, alloyc, src)
		}
	})
	t.Run("examples", func(t *testing.T) {
		for _, src := range glob(t, "../examples/*.alloy") {
			if _, err := os.Stat(base(src) + ".out"); err == nil {
				runCase(t, alloyc, src)
			}
		}
	})
	t.Run("fail", func(t *testing.T) {
		for _, src := range glob(t, "fail/*.alloy") {
			failCase(t, alloyc, src)
		}
	})
}

var usesTasks = regexp.MustCompile(`\bgo\s+[\w.]+\(|\bgo (own )?func|\bparallel\(`)

func glob(t *testing.T, pattern string) []string {
	files, err := filepath.Glob(pattern)
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func base(src string) string { return strings.TrimSuffix(src, ".alloy") }

func optional(path string) (string, bool) {
	b, err := os.ReadFile(path)
	return string(b), err == nil
}

// command runs a program with a time limit and returns stdout, stderr and the
// exit status (-1 if it was killed).
func command(dir, stdin string, limit time.Duration, name string, args ...string) (string, string, int) {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(stdin)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	cmd.WaitDelay = time.Second
	err := cmd.Run()
	code := 0
	if cmd.ProcessState != nil {
		code = cmd.ProcessState.ExitCode()
	} else if err != nil {
		code = -1
	}
	if ctx.Err() != nil {
		errOut.WriteString("\n(timed out)")
	}
	return out.String(), errOut.String(), code
}

// needs skips a program that uses a device this system doesn't have.
func needs(t *testing.T, text []byte) {
	if runtime.GOOS == "darwin" && bytes.Contains(text, []byte("/dev/full")) {
		t.Skip("macOS has no /dev/full")
	}
}

func runCase(t *testing.T, alloyc, src string) {
	t.Run(filepath.Base(base(src)), func(t *testing.T) {
		t.Parallel()
		abs, err := filepath.Abs(src)
		if err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		bin := filepath.Join(dir, "prog")
		args := []string{"build", "-o", bin}
		if o := os.Getenv("ALLOY_OPT"); o != "" {
			args = append(args, "-O"+o)
		}
		text, err := os.ReadFile(src)
		if err != nil {
			t.Fatal(err)
		}
		needs(t, text)
		memcheck := os.Getenv("ALLOY_MEMCHECK") == "valgrind" && !usesTasks.Match(text)
		if memcheck {
			args = append(args, "-cpu", "baseline", "-g")
		}
		switch v := os.Getenv("ALLOY_SANITIZE"); v {
		case "", "0":
		case "1":
			args = append(args, "--sanitize", "-g", "-cpu", "baseline")
		default:
			args = append(args, "--sanitize="+v, "-g", "-cpu", "baseline")
		}
		if out, errOut, code := command(dir, "", 2*time.Minute, alloyc, append(args, abs)...); code != 0 {
			t.Fatalf("compile failed (%d):\n%s%s", code, out, errOut)
		}

		want, ok := optional(base(src) + ".out")
		if !ok {
			t.Fatal("no .out file")
		}
		stdin, _ := optional(base(src) + ".in")
		wantCode := 0
		if s, ok := optional(base(src) + ".code"); ok {
			wantCode, err = strconv.Atoi(strings.TrimSpace(s))
			if err != nil {
				t.Fatal(err)
			}
		}

		name, runArgs := bin, []string(nil)
		if memcheck {
			name = "valgrind"
			runArgs = []string{"-q", "--error-exitcode=99", "--max-stackframe=100000000", bin}
			// A panic leaves memory behind on purpose.
			if wantCode == 0 {
				runArgs = append([]string{"--leak-check=full", "--errors-for-leak-kinds=definite"}, runArgs...)
			}
		}
		out, errOut, code := command(dir, stdin, time.Minute, name, runArgs...)
		if code != wantCode {
			t.Errorf("exit status %d, want %d\nstderr:\n%s", code, wantCode, errOut)
		}
		if out != want {
			t.Errorf("stdout differs:\n--- got\n%s--- want\n%s", out, want)
		}
		if s, ok := optional(base(src) + ".err"); ok {
			if s = strings.TrimSpace(s); !strings.Contains(errOut, s) {
				t.Errorf("stderr lacks %q:\n%s", s, errOut)
			}
		}
	})
}

func failCase(t *testing.T, alloyc, src string) {
	t.Run(filepath.Base(base(src)), func(t *testing.T) {
		t.Parallel()
		text, err := os.ReadFile(src)
		if err != nil {
			t.Fatal(err)
		}
		first, _, _ := strings.Cut(string(text), "\n")
		want, ok := strings.CutPrefix(first, "// error: ")
		if !ok {
			t.Fatal("first line is not // error: text")
		}
		out, errOut, code := command(".", "", 2*time.Minute, alloyc, "check", src)
		all := out + errOut
		switch {
		case code == 0:
			t.Errorf("accepted; want an error containing %q", want)
		case code != 1 || strings.Contains(all, "panic:") || strings.Contains(all, "goroutine "):
			t.Errorf("compiler crashed (status %d):\n%s", code, all)
		case !strings.Contains(all, want):
			t.Errorf("error does not contain %q:\n%s", want, all)
		}
	})
}
