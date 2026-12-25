package tests

import (
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// TestProgramTests runs "alloyc test" on the larger programs in ../examples,
// which have tests of their own.
func TestProgramTests(t *testing.T) {
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang is not installed")
	}
	alloyc := filepath.Join(t.TempDir(), "alloyc")
	if out, err := exec.Command("go", "build", "-o", alloyc, "github.com/anicoll/alloy/lang/cmd/alloyc").CombinedOutput(); err != nil {
		t.Fatalf("building alloyc: %v\n%s", err, out)
	}
	for _, name := range []string{"sift", "tack", "press", "vault"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			out, errOut, code := command(filepath.Join("../examples", name), "", 5*time.Minute, alloyc, "test", "./...")
			if code != 0 {
				t.Errorf("exit status %d\n%s%s", code, out, errOut)
			}
		})
	}
}
