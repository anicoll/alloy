package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/testexec"
)

// slotDefects are programs whose output -slots changed at 8c13d337a, with a
// blocker each decline must name.
var slotDefects = []struct{ fixture, pattern, run, blocker string }{
	{"slot_elemaddr_store", ".", ".", "holder_published"},
	{"slot_elemaddr_arg", ".", ".", "holder_published"},
	{"slot_global_addr", ".", ".", "holder_published"},
	{"slot_global_copy", ".", ".", "holder_copied"},
	{"slot_convert", ".", ".", "holder_type_converted"},
	{"slot_open_world", "./lib", ".", "accessor_not_analysed"},
	{"slot_complit_copy", ".", ".", "holder_copied"},
	{"slot_outer_copy", ".", ".", "holder_copied"},
	{"slot_slice_append", ".", ".", "holder_copied"},
	{"slot_global_assign", ".", ".", "holder_copied"},
	{"slot_alias_type", ".", ".", "reader_returns_alias"},
	{"slot_iface_method", ".", ".", "reader_returns_alias"},
}

func goCmd(t *testing.T, dir string, args ...string) (string, error) {
	t.Helper()
	cmd := testexec.Command("go", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// slotReuse runs golife reuse -slots and returns its text report and the
// overlay, "" when nothing was rewritten.
func slotReuse(t *testing.T, bin, dir string, patterns ...string) (string, string) {
	t.Helper()
	out := t.TempDir()
	rep, err := testexec.Command(bin, append([]string{"reuse", "-slots", "-dir", dir, "-out", out}, patterns...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("golife reuse: %v\n%s", err, rep)
	}
	overlay := filepath.Join(out, "overlay.json")
	if _, err := os.Stat(overlay); err != nil {
		return string(rep), ""
	}
	return string(rep), overlay
}

// Issue #171: an old slot value that stays reachable keeps its contents.
func TestSlotReusePreservesReachableOldValues(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	bin := buildGolife(t)
	for _, tc := range slotDefects {
		t.Run(tc.fixture, func(t *testing.T) {
			t.Parallel()
			dir := fixtureDir("ownership171", tc.fixture)
			rep, overlay := slotReuse(t, bin, dir, tc.pattern)
			stock, err := goCmd(t, dir, "run", tc.run)
			if err != nil || stock != "aaaa\n" {
				t.Fatalf("stock: %v %q", err, stock)
			}
			if overlay != "" {
				if got, err := goCmd(t, dir, "run", "-overlay="+overlay, tc.run); err != nil || got != stock {
					t.Errorf("rewritten output %q (%v), stock %q", got, err, stock)
				}
			}
			if strings.Contains(rep, "TRANSFORMED") || !strings.Contains(rep, tc.blocker) {
				t.Errorf("want a decline naming %s:\n%s", tc.blocker, rep)
			}
		})
	}
}

// A test file can read a slot in a way the package does not. The overlay may
// be used with go test, so the test files count.
func TestSlotReuseCountsTestFiles(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	bin := buildGolife(t)
	dir := fixtureDir("ownership171", "slot_test_accessor")
	rep, overlay := slotReuse(t, bin, dir, ".")
	if out, err := goCmd(t, dir, "test", "-count=1", "."); err != nil {
		t.Fatalf("stock test: %v\n%s", err, out)
	}
	if overlay != "" {
		if out, err := goCmd(t, dir, "test", "-count=1", "-overlay="+overlay, "."); err != nil {
			t.Errorf("the rewrite breaks a passing test: %v\n%s", err, out)
		}
	}
	if strings.Contains(rep, "TRANSFORMED") || !strings.Contains(rep, "reader_returns_alias") {
		t.Errorf("want a decline that names the test's reader:\n%s", rep)
	}
}

// The control: with every importer and test file loaded, a store whose readers
// only read is rewritten, the program and its tests behave as before, and the
// reuse is real.
func TestSlotReuseControl(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	bin := buildGolife(t)
	dir := fixtureDir("ownership171", "slot_control")
	rep, overlay := slotReuse(t, bin, dir, "./...")
	if !strings.Contains(rep, "TRANSFORMED") || overlay == "" {
		t.Fatalf("the control was not rewritten:\n%s", rep)
	}
	stock, err := goCmd(t, dir, "run", ".")
	if err != nil {
		t.Fatalf("%v\n%s", err, stock)
	}
	got, err := goCmd(t, dir, "run", "-overlay="+overlay, ".")
	if err != nil {
		t.Fatalf("%v\n%s", err, got)
	}
	if want := strings.Replace(stock, "allocates: true", "allocates: false", 1); got != want || want == stock {
		t.Errorf("rewritten output %q, stock %q", got, stock)
	}
	if out, err := goCmd(t, dir, "test", "-count=1", "-overlay="+overlay, "./..."); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
}
