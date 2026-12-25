package tests

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestCompat builds and runs the frozen programs in ../compat with the
// current compiler. They are written against the draft-0 surface and must
// keep compiling, produce no warnings, and give the same output: a
// deliberate breaking change updates them and the changelog together
// (docs/STABILITY.md).
func TestCompat(t *testing.T) {
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang is not installed: the compat programs need it to link")
	}
	tmp := t.TempDir()
	alloyc := filepath.Join(tmp, "alloyc")
	build := exec.Command("go", "build", "-o", alloyc, "github.com/anicoll/alloy/lang/cmd/alloyc")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building alloyc: %v\n%s", err, out)
	}
	for _, src := range glob(t, "../compat/*.alloy") {
		t.Run(filepath.Base(base(src)), func(t *testing.T) {
			abs, err := filepath.Abs(src)
			if err != nil {
				t.Fatal(err)
			}
			want, ok := optional(base(src) + ".out")
			if !ok {
				t.Fatal("no .out file")
			}
			// check first: no errors, and no warnings.
			out, errOut, code := command(t.TempDir(), "", time.Minute, alloyc, "check", abs)
			if code != 0 {
				t.Fatalf("check exit %d:\n%s%s", code, out, errOut)
			}
			if strings.Contains(errOut, "warning:") {
				t.Fatalf("compat program warns:\n%s", errOut)
			}
			dir := t.TempDir()
			bin := filepath.Join(dir, "prog")
			if out, errOut, code := command(dir, "", 2*time.Minute, alloyc, "build", "-o", bin, abs); code != 0 {
				t.Fatalf("build exit %d:\n%s%s", code, out, errOut)
			}
			got, _, code := command(dir, "", time.Minute, bin)
			if code != 0 {
				t.Fatalf("exit %d, want 0", code)
			}
			if got != want {
				t.Fatalf("stdout differs:\n--- got\n%s--- want\n%s", got, want)
			}
		})
	}
}
