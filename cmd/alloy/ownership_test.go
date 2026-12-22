package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/slotgen"
)

// Issue #171: alloy build and alloy test apply the same slot decisions as
// golife reuse, with the packages' test files taken into account.
func TestOptimisedSlotsKeepReachableValues(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	t.Setenv(slotgen.UnsafeEnv, "1") // slot reuse is switched off (docs/research/171)
	dir := func(name string) string {
		d, err := filepath.Abs(filepath.Join("..", "..", "testdata", "ownership171", name))
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	t.Run("a test reads the replaced value", func(t *testing.T) {
		out, errOut, code := runAlloy(t, dir("slot_test_accessor"), nil, "test", "-optimise", "-slots", "-count=1", ".")
		if code != 0 || !strings.Contains(errOut, "0 eligible sites") {
			t.Errorf("exit %d\n%s%s", code, out, errOut)
		}
		out, _, _ = runAlloy(t, dir("slot_test_accessor"), nil, "analyse", "-slots", ".")
		if !strings.Contains(out, "reader_returns_alias") {
			t.Errorf("analyse must name the reason:\n%s", out)
		}
	})
	t.Run("control", func(t *testing.T) {
		out, errOut, code := runAlloy(t, dir("slot_control"), nil, "test", "-optimise", "-slots", "-count=1", "./...")
		if code != 0 || !strings.Contains(errOut, "1 proposed site(s)") || !strings.Contains(out, "ok") {
			t.Errorf("exit %d\n%s%s", code, out, errOut)
		}
	})
	t.Run("a method called through an interface reads it", func(t *testing.T) {
		bin := filepath.Join(t.TempDir(), "prog")
		if _, errOut, code := runAlloy(t, dir("slot_iface_method"), nil, "build", "-optimise", "-slots", "-o", bin, "."); code != 0 || !strings.Contains(errOut, "0 eligible sites") {
			t.Errorf("exit %d\n%s", code, errOut)
		}
	})
}
