package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// Issue #171: every alloy command gives a loop allocation the same answer, for
// the same named reason, as golife reuse does.
func TestLoopOwnershipReasonIsTheSameEverywhere(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	for _, tc := range []struct {
		fixture, reason string
		flags           []string
	}{
		{"bytes_generic_iface", "instantiation_not_analysed", nil},
		{"bytes_deep_chain", "callee_retains", nil},
		{"growth_generic_iface", "instantiation_not_analysed", []string{"-growth"}},
		{"regions_generic_iface", "instantiation_not_analysed", []string{"-regions"}},
		{"typed_deep_chain", "callee_retains", []string{"-typed"}},
	} {
		t.Run(tc.fixture, func(t *testing.T) {
			dir, err := filepath.Abs(filepath.Join("..", "..", "testdata", "ownership171", tc.fixture))
			if err != nil {
				t.Fatal(err)
			}
			run := func(args ...string) (string, string) {
				out, errOut, code := runAlloy(t, dir, nil, append(append(args[:1:1], tc.flags...), args[1:]...)...)
				if code != 0 {
					t.Fatalf("alloy %v: exit %d\n%s%s", args, code, out, errOut)
				}
				return out, errOut
			}
			for _, cmd := range []string{"analyse", "suggest"} {
				if out, _ := run(cmd, "."); !strings.Contains(out, tc.reason) {
					t.Errorf("alloy %s must name %s:\n%s", cmd, tc.reason, out)
				}
			}
			if out, _ := run("diff", "."); strings.Contains(out, "@@") {
				t.Errorf("alloy diff proposes a change:\n%s", out)
			}
			bin := filepath.Join(t.TempDir(), "prog")
			if _, errOut := run("build", "-optimise", "-o", bin, "."); !strings.Contains(errOut, "0 eligible sites") {
				t.Errorf("alloy build: %s", errOut)
			}
			if _, errOut := run("test", "-optimise", "."); !strings.Contains(errOut, "0 eligible sites") {
				t.Errorf("alloy test: %s", errOut)
			}
		})
	}
}
