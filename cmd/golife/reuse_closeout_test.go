package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/slotgen"
)

// Regression coverage from the #92 closeout. The fixtures are the audit
// reproducers in docs/audit/closeout/testdata (named by finding ID) and, for
// the growth form of RT-003, testdata/closeout/rt003_growth.

func closeoutDir(rel ...string) string {
	p, _ := filepath.Abs(filepath.Join(append([]string{"..", "..", "docs", "audit", "closeout", "testdata"}, rel...)...))
	return p
}

type closeoutReport struct {
	Overlay string
	Sites   []struct {
		Function, Var, Reason, Kind string
		Transformed                 bool
	}
}

// reuseDir runs `golife reuse -format=json -out` on dir, which may be a
// read-only checkout: the fixture is copied to a scratch module first, so
// paths in the report are the scratch ones.
func reuseDir(t *testing.T, bin, dir string, args ...string) (string, closeoutReport) {
	t.Helper()
	work := t.TempDir()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		if e.IsDir() || e.Name() == "README.md" {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(work, e.Name()), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(work, "go.mod")); err != nil {
		if err := os.WriteFile(filepath.Join(work, "go.mod"), []byte("module closeoutcase\n\ngo 1.23\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	all := append([]string{"reuse", "-format=json", "-out", filepath.Join(work, "_out"), "-dir", work}, args...)
	raw, err := exec.Command(bin, append(all, ".")...).Output()
	if err != nil {
		t.Fatalf("golife %v: %v\n%s", all, err, raw)
	}
	var rep closeoutReport
	if err := json.Unmarshal(raw, &rep); err != nil {
		t.Fatalf("%v\n%s", err, raw)
	}
	return work, rep
}

func buildAndRun(t *testing.T, dir, overlay string) string {
	t.Helper()
	exe := filepath.Join(t.TempDir(), "prog")
	args := []string{"build", "-o", exe}
	if overlay != "" {
		args = append(args, "-overlay", overlay)
	}
	cmd := exec.Command("go", append(args, ".")...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	out, err := exec.Command(exe).CombinedOutput()
	if err != nil {
		t.Fatalf("run: %v\n%s", err, out)
	}
	return string(out)
}

var mallocsRe = regexp.MustCompile(`mallocs per call: ([0-9.]+)`)

func mallocs(t *testing.T, out string) float64 {
	t.Helper()
	m := mallocsRe.FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("no malloc count in %q", out)
	}
	v, _ := strconv.ParseFloat(m[1], 64)
	return v
}

// RT-003 (contained): the stock compiler keeps the fixture's buffer off the
// heap, so no reuse pass may add a heap allocation. The stack filter runs for
// every reuse run, not only -typed.
func TestReuseDoesNotAddHeapAllocationRT003(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	t.Setenv(slotgen.UnsafeEnv, "1") // slot reuse is switched off (docs/research/171)
	bin := buildGolife(t)
	for _, args := range [][]string{
		nil,
		{"-typed"},
		{"-growth", "-slots", "-regions"},
		{"-typed", "-growth", "-slots", "-regions"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			dir, rep := reuseDir(t, bin, closeoutDir("RT-003"), args...)
			for _, s := range rep.Sites {
				if s.Transformed {
					t.Errorf("a stack-allocated buffer must not be rewritten: %+v", s)
				}
			}
			found := false
			for _, s := range rep.Sites {
				found = found || strings.Contains(s.Reason, "already keeps this allocation off the heap")
			}
			if !found {
				t.Errorf("no site declined for the stack filter: %+v", rep.Sites)
			}
			stock := buildAndRun(t, dir, "")
			if mallocs(t, stock) != 0 {
				t.Fatalf("fixture premise: the stock program should not allocate: %q", stock)
			}
			if rep.Overlay != "" {
				if got := buildAndRun(t, dir, rep.Overlay); mallocs(t, got) > mallocs(t, stock) {
					t.Errorf("rewritten program allocates more than stock:\nstock %q\nrewritten %q", stock, got)
				}
			}
		})
	}
}

// The growth form of RT-003: stock Go allocates this append loop three times
// per call, and the growth rewrite must never allocate more than stock.
func TestGrowthDoesNotAddHeapAllocationRT003(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	bin := buildGolife(t)
	dir, rep := reuseDir(t, bin, filepath.Join("..", "..", "testdata", "closeout", "rt003_growth"), "-growth")
	if rep.Overlay == "" {
		t.Fatalf("expected the growth site to be rewritten: %+v", rep.Sites)
	}
	stock, got := buildAndRun(t, dir, ""), buildAndRun(t, dir, rep.Overlay)
	if mallocs(t, got) > mallocs(t, stock) {
		t.Errorf("growth rewrite allocates more than stock:\nstock %q\nrewritten %q", stock, got)
	}
}

var idleHeapRe = regexp.MustCompile(`heap MiB while idle: ([0-9]+)`)

// RT-001 (#121): typed reuse must not keep the previous iteration's referents
// reachable while the program is idle.
func TestTypedSliceRetentionRT001(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	bin := buildGolife(t)
	dir, rep := reuseDir(t, bin, closeoutDir("RT-001", "typed_slice_min"), "-typed")
	if rep.Overlay == "" {
		t.Fatalf("the fixture is expected to be transformed: %+v", rep.Sites)
	}
	heap := func(out string) []int {
		var v []int
		for _, m := range idleHeapRe.FindAllStringSubmatch(out, -1) {
			n, _ := strconv.Atoi(m[1])
			v = append(v, n)
		}
		return v
	}
	orig, rewritten := heap(buildAndRun(t, dir, "")), heap(buildAndRun(t, dir, rep.Overlay))
	if len(orig) == 0 || len(orig) != len(rewritten) {
		t.Fatalf("unexpected measurements: %v %v", orig, rewritten)
	}
	for i := range orig {
		if rewritten[i] > orig[i]+1 {
			t.Errorf("idle heap MiB: rewritten %v exceeds stock %v", rewritten, orig)
		}
	}
}

// The same contract on every way out of an iteration, by live and by
// pointer-scannable heap.
func TestTypedRetentionExitsRT001(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	bin := buildGolife(t)
	dir, rep := reuseDir(t, bin, filepath.Join("..", "..", "testdata", "closeout", "rt001_retention"), "-typed", "-typed-escape=false")
	done := map[string]bool{}
	for _, s := range rep.Sites {
		done[s.Function] = done[s.Function] || s.Transformed
		if s.Function == "blocked" && !strings.Contains(s.Reason, "retained_across_unproven_call") {
			t.Errorf("an iteration that can block on a channel must be declined: %+v", s)
		}
	}
	measure := func(out string) map[string][2]int {
		m := map[string][2]int{}
		for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
			f := strings.Fields(line)
			if len(f) != 3 {
				t.Fatalf("unexpected output %q", out)
			}
			heap, _ := strconv.Atoi(f[1])
			scan, _ := strconv.Atoi(f[2])
			m[f[0]] = [2]int{heap, scan}
		}
		return m
	}
	stock, got := measure(buildAndRun(t, dir, "")), measure(buildAndRun(t, dir, rep.Overlay))
	for _, c := range []string{"fallThrough", "continued", "labeledContinue", "broke", "brokeOuter", "nested", "panicked", "record", "recordValue", "recordLarge", "recordBreak", "recordBreakCond", "recordBreakNested", "brokeCond"} {
		fn := c
		if c == "panicked" {
			fn = "boom"
		}
		if !done[fn] {
			t.Errorf("%s: premise: the site must be transformed: %+v", c, rep.Sites)
			continue
		}
		s, ok := stock[c]
		g, ok2 := got[c]
		if !ok || !ok2 {
			t.Errorf("%s: no measurement", c)
		} else if g[0] > s[0]+2 || g[1] > s[1]+2 {
			t.Errorf("%s: idle heap/scan MiB: rewritten %v exceeds stock %v", c, g, s)
		}
	}
}

// CF-004 (refuted): runtime.Goexit with deferred readers. Alloy neither
// analyses these as transferable nor rewrites them (the blanket deferred_use
// blocker), and the native shadow reports a release that the program
// performs before a deferred reader. The two controls stay clean.
func TestGoexitDeferredReadersSafeCF004(t *testing.T) {
	if testing.Short() {
		t.Skip("runs instrumented programs")
	}
	t.Setenv(slotgen.UnsafeEnv, "1") // slot reuse is switched off (docs/research/171)
	bin := buildGolife(t)
	cases := []struct {
		fixture string
		native  string // substring of the native shadow's report; "" means clean
	}{
		{"unsafe_order", "unsynchronized_release"},
		{"defer_arg_loop", "access_after_release"},
		{"released_reader", "outstanding_release"}, // conservative false alarm, fail-closed
		{"safe_order", ""},                         // positive control
		{"goexit_helper", ""},                      // positive control
	}
	for _, c := range cases {
		t.Run(c.fixture, func(t *testing.T) {
			dir := closeoutDir("CF-004", c.fixture)
			an, _ := exec.Command(bin, "analyse", "-dir", dir, ".").CombinedOutput()
			decisions := 0
			for _, line := range strings.Split(string(an), "\n") {
				if f := strings.Fields(line); len(f) >= 1 && f[0] == "decision" {
					decisions++
					if len(f) != 2 || f[1] != "unknown" {
						t.Errorf("every site must stay unknown, got %q", line)
					}
				}
			}
			if decisions == 0 {
				t.Errorf("analyse reported no decisions:\n%s", an)
			}
			out, err := exec.Command(bin, "reuse", "-typed", "-typed-escape=false", "-growth", "-slots", "-regions", "-dir", dir, ".").CombinedOutput()
			if err != nil || !strings.Contains(string(out), "0 transformed") {
				t.Errorf("no site may be transformed (err %v):\n%s", err, out)
			}
			nat := runNative(t, bin, dir, nil)
			if c.native == "" {
				if !strings.Contains(nat, "no violations observed") {
					t.Errorf("control must be clean:\n%s", nat)
				}
			} else if !strings.Contains(nat, c.native) {
				t.Errorf("native shadow must report %s:\n%s", c.native, nat)
			}
		})
	}
	t.Run("verify_controls", func(t *testing.T) {
		for _, f := range []string{"safe_order", "goexit_helper"} {
			out, _ := exec.Command(bin, "verify", "-differential", "-dir", closeoutDir("CF-004", f), ".").CombinedOutput()
			if !strings.Contains(string(out), "model:  []") || !strings.Contains(string(out), "native: []") {
				t.Errorf("%s: neither model nor native may report a violation class:\n%s", f, out)
			}
		}
	})
}

// The compiler escape run is on by default, so it must work for every shape
// of package pattern (it once failed for several packages, then for
// libraries only): a library alone, nested libraries, and main plus library.
// Each package holds one heap-sized make loop, and every one is rewritten.
func TestReuseMultiPackagePattern(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	bin := buildGolife(t)
	cases := []struct {
		fixture  string
		patterns []string
		want     int
		run      bool // has a main package to run
	}{
		{"multipkg", []string{"./..."}, 2, true},
		{"lib_single", []string{"."}, 1, false},
		{"libs_nested", []string{"./..."}, 3, false},
		{"libs_nested", []string{"./a", "./a/b"}, 2, false},
	}
	for _, c := range cases {
		for _, extra := range [][]string{{}, {"-typed"}} {
			t.Run(c.fixture+"/"+strings.Join(c.patterns, ",")+"/"+strings.Join(extra, ""), func(t *testing.T) {
				src, _ := filepath.Abs(filepath.Join("..", "..", "testdata", "closeout", c.fixture))
				out := t.TempDir()
				args := append([]string{"reuse", "-format=json", "-out", out, "-dir", src}, extra...)
				raw, err := exec.Command(bin, append(args, c.patterns...)...).CombinedOutput()
				if err != nil {
					t.Fatalf("golife %v: %v\n%s", args, err, raw)
				}
				var rep closeoutReport
				if err := json.Unmarshal(raw, &rep); err != nil {
					t.Fatalf("%v\n%s", err, raw)
				}
				n := 0
				for _, s := range rep.Sites {
					if s.Transformed {
						n++
					}
				}
				if n != c.want {
					t.Errorf("%d sites transformed, want %d: %+v", n, c.want, rep.Sites)
				}
				if c.run {
					if a, b := buildAndRun(t, src, ""), buildAndRun(t, src, rep.Overlay); a != b {
						t.Errorf("output changed: %q vs %q", a, b)
					}
				} else if rep.Overlay != "" {
					cmd := exec.Command("go", append([]string{"build", "-overlay", rep.Overlay}, c.patterns...)...)
					cmd.Dir = src
					if b, err := cmd.CombinedOutput(); err != nil {
						t.Errorf("rewritten libraries do not build: %v\n%s", err, b)
					}
				}
			})
		}
	}
}
