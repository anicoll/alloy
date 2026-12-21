package main

import (
	"encoding/json"
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// B10 (#121): a rewrite that does not compile must not end in exit status 0.
// The fixture's test file collides with a generated name, so the program
// builds and only its test build fails.
func TestReuseReportsBuildFailureB10(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the compiler")
	}
	bin := buildGolife(t)
	dir, _ := filepath.Abs(filepath.Join("..", "..", "testdata", "closeout", "b10_testpkg"))
	for name, out := range map[string][]string{"no_out": nil, "out": {"-out", t.TempDir()}} {
		t.Run(name, func(t *testing.T) {
			args := append([]string{"reuse", "-format=json", "-dir", dir}, out...)
			raw, err := exec.Command(bin, append(args, ".")...).Output()
			var ee *exec.ExitError
			if !errors.As(err, &ee) || ee.ExitCode() != 1 {
				t.Errorf("want exit status 1, got %v", err)
			}
			var rep struct {
				Transformed int
				Compiled    string
				Error       string `json:"compile_error"`
			}
			if err := json.Unmarshal(raw, &rep); err != nil {
				t.Fatalf("%v\n%s", err, raw)
			}
			if rep.Transformed != 1 || rep.Compiled != "failed" || !strings.Contains(rep.Error, "redeclared") {
				t.Errorf("rewritten and compiled must be reported separately: %+v", rep)
			}
		})
	}
	text, err := exec.Command(bin, "reuse", "-dir", dir, ".").Output()
	if err == nil || strings.Contains(string(text), "TRANSFORMED") || !strings.Contains(string(text), "compiled: FAILED") {
		t.Errorf("text report must not claim success (err %v):\n%s", err, text)
	}
}
