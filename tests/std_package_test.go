package tests

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A std package can host its own _test.alloy files: in test mode the
// files declaring the package load from disk at std privilege, beside
// black-box package-main tests (#335).
func TestStdPackageTests(t *testing.T) {
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang is not installed")
	}
	tmp := t.TempDir()
	alloyc := filepath.Join(tmp, "alloyc")
	build := exec.Command("go", "build", "-o", alloyc, "github.com/anicoll/alloy/cmd/alloyc")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building alloyc: %v\n%s", err, out)
	}
	want := map[string][]string{
		"strconv": {"TestItoaAtoi", "TestFormatParseIntBase16", "TestWhiteBoxDigit", "TestRoundTripProperty"},
		"json":    {"TestRoundTrip", "TestScalars", "TestRoundTripProperty"},
		"sort":    {"TestInts", "TestIntsProperty"},
	}
	for _, pkg := range []string{"strconv", "json", "sort"} {
		dir, err := filepath.Abs(filepath.Join("..", "std", pkg))
		if err != nil {
			t.Fatal(err)
		}
		out, errOut, code := command(dir, "", time.Minute, alloyc, "test", "-v", dir)
		if code != 0 {
			t.Errorf("%s: exit status %d:\n%s%s", pkg, code, out, errOut)
			continue
		}
		if strings.Contains(out+errOut, "no tests to run") || !strings.Contains(out, "--- PASS") {
			t.Errorf("%s: no tests ran:\n%s%s", pkg, out, errOut)
		}
		for _, name := range want[pkg] {
			if !strings.Contains(out, "--- PASS: "+name) {
				t.Errorf("%s: %s did not pass:\n%s%s", pkg, name, out, errOut)
			}
		}
	}
}
