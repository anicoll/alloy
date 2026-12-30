package tests

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestKeyvalDemo runs the fields-loop demo package's own tests.
func TestKeyvalDemo(t *testing.T) {
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang is not installed")
	}
	tmp := t.TempDir()
	alloyc := filepath.Join(tmp, "alloyc")
	build := exec.Command("go", "build", "-o", alloyc, "github.com/anicoll/alloy/cmd/alloyc")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building alloyc: %v\n%s", err, out)
	}
	dir, err := filepath.Abs("../examples/keyval")
	if err != nil {
		t.Fatal(err)
	}
	out, errOut, code := command(tmp, "", 2*time.Minute, alloyc, "test", "-v", dir)
	if code != 0 {
		t.Errorf("alloyc test exit status %d:\n%s%s", code, out, errOut)
	}
	for _, want := range []string{"PASS: TestRoundTripPerson", "PASS: TestBagListField", "PASS: TestUnexportedField"} {
		if !strings.Contains(out+errOut, want) {
			t.Errorf("no %q in:\n%s%s", want, out, errOut)
		}
	}
}
