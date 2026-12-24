package interp_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/anicoll/alloy/lang/driver"
	"github.com/anicoll/alloy/lang/mir/interp"
)

func run(t *testing.T, src string, noOpt bool) (interp.Result, error) {
	t.Helper()
	var msg bytes.Buffer
	p, err := driver.MIR(driver.Options{Input: src, Opt: 3, NoMIROpt: noOpt, Stdout: &msg, Stderr: &msg})
	if err != nil {
		t.Fatalf("%v\n%s", err, msg.String())
	}
	return interp.Run(p, 3_000_000)
}

// The corpus is run by the interpreter, before and after the MIR optimiser:
// every program prints what its .out file says without one bad access or leak.
// Programs using what the interpreter lacks are skipped.
func TestCorpus(t *testing.T) {
	files, _ := filepath.Glob("../../tests/run/*.alloy")
	if len(files) == 0 {
		t.Fatal("no corpus")
	}
	ran := 0
	for _, src := range files {
		base := strings.TrimSuffix(src, ".alloy")
		if _, err := os.Stat(base + ".in"); err == nil {
			continue
		}
		want, err := os.ReadFile(base + ".out")
		if err != nil {
			continue
		}
		code := 0
		if b, err := os.ReadFile(base + ".code"); err == nil {
			code, _ = strconv.Atoi(strings.TrimSpace(string(b)))
		}
		t.Run(filepath.Base(base), func(t *testing.T) {
			for _, noOpt := range []bool{true, false} {
				res, err := run(t, src, noOpt)
				if errors.Is(err, interp.ErrUnsupported) {
					t.Skip(err)
				}
				if err != nil {
					t.Fatalf("no MIR optimiser %v: %v", noOpt, err)
				}
				if res.Exit != code {
					t.Errorf("no MIR optimiser %v: exit %d, want %d", noOpt, res.Exit, code)
				}
				if res.Stdout != string(want) {
					t.Errorf("no MIR optimiser %v: stdout differs:\n--- got\n%s--- want\n%s", noOpt, res.Stdout, want)
				}
			}
			ran++
		})
	}
	t.Logf("%d of %d programs interpreted", ran, len(files))
}
