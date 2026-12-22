package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/allocid"
	"github.com/anicoll/alloy/internal/ownership"
	"github.com/anicoll/alloy/internal/slotgen"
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
	// Reported against f3ecd338c: methods of generic types that are called only
	// through an interface, and a container copied out of another struct.
	{"slot_generic_iface", ".", ".", "reader_returns_alias"},
	{"slot_generic_embedded", ".", ".", "reader_returns_alias"},
	{"slot_generic_indirect", ".", ".", "reader_returns_alias"},
	{"slot_generic_closer", ".", ".", "reader_retains"},
	{"slot_generic_storer", ".", ".", "container_holds_foreign_storage"},
	{"slot_result_field", ".", ".", "holder_copied"},
	{"slot_linkname", "./...", ".", "holder_reaches_reflect_or_unsafe"},
}

// slotSharedDefects put one allocation in several slots by running one store
// repeatedly, also reported against f3ecd338c.
var slotSharedDefects = []string{"slot_shared_alloc", "slot_shared_two_objects", "slot_shared_goto", "slot_shared_conditional"}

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
	t.Setenv(slotgen.UnsafeEnv, "1") // slot reuse is switched off (docs/research/171)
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

// Issue #171: two slots that share an allocation are not rewritten in place,
// and the decline names the store that shares it.
func TestSlotReuseNeedsAFreshAllocationPerStore(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	t.Setenv(slotgen.UnsafeEnv, "1") // slot reuse is switched off (docs/research/171)
	bin := buildGolife(t)
	for _, fixture := range slotSharedDefects {
		t.Run(fixture, func(t *testing.T) {
			t.Parallel()
			dir := fixtureDir("ownership171", fixture)
			rep, overlay := slotReuse(t, bin, dir, ".")
			stock, err := goCmd(t, dir, "run", ".")
			if err != nil || stock == "" {
				t.Fatalf("stock: %v %q", err, stock)
			}
			if overlay != "" {
				if got, err := goCmd(t, dir, "run", "-overlay="+overlay, "."); err != nil || got != stock {
					t.Errorf("rewritten output %q (%v), stock %q", got, err, stock)
				}
			}
			sites, err := testexec.Command(bin, "slots", "-dir", dir, ".").CombinedOutput()
			if err != nil || strings.Contains(rep, "TRANSFORMED") || strings.Contains(string(sites), "ELIGIBLE") || !strings.Contains(string(sites), "stored_value_not_fresh") {
				t.Errorf("want a decline naming stored_value_not_fresh (%v):\n%s\n%s", err, rep, sites)
			}
		})
	}
}

// slotMoveDefects are programs in which the statement that is rewritten is not
// the store that the analysis accepted, or not a store into the slot that the
// rewrite looked up. Reported against 23417c5, except the last one.
var slotMoveDefects = []struct{ fixture, blocker string }{
	{"slot_copy_moves_container", "slot_may_move"},
	{"slot_copy_moves_container_star", "slot_may_move"},
	{"slot_copy_multi_dst", "slot_may_move"},
	{"slot_copy_nil_out", "slot_may_move"},
	{"slot_copy_pkg_level_chain", "slot_may_move"},
	{"slot_line_dup", "line_directive"},
	{"slot_line_dup", "store_not_analysed"},
	{"slot_unsafe_slice_neighbour", "holder_reaches_reflect_or_unsafe"},
	{"slot_line_other_file", "store_not_analysed"},
}

// Issue #171: the slot that the rewrite takes storage from is the slot that the
// analysed store writes to.
func TestSlotReuseRewritesTheAnalysedStore(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	t.Setenv(slotgen.UnsafeEnv, "1") // slot reuse is switched off (docs/research/171)
	bin := buildGolife(t)
	for _, tc := range slotMoveDefects {
		t.Run(tc.fixture, func(t *testing.T) {
			t.Parallel()
			dir := fixtureDir("ownership171", tc.fixture)
			rep, overlay := slotReuse(t, bin, dir, ".")
			if strings.Contains(rep, "TRANSFORMED") || !strings.Contains(rep, tc.blocker) {
				t.Errorf("want a decline naming %s:\n%s", tc.blocker, rep)
			}
			if overlay == "" {
				return
			}
			stock, err := goCmd(t, dir, "run", ".")
			if err != nil {
				t.Fatalf("stock: %v %q", err, stock)
			}
			if got, err := goCmd(t, dir, "run", "-overlay="+overlay, "."); err != nil || got != stock {
				t.Errorf("rewritten output %q (%v), stock %q", got, err, stock)
			}
		})
	}
}

// A test file can read a slot in a way the package does not. The overlay may
// be used with go test, so the test files count, for golife slots as well.
func TestSlotReuseCountsTestFiles(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	t.Setenv(slotgen.UnsafeEnv, "1") // slot reuse is switched off (docs/research/171)
	bin := buildGolife(t)
	for _, fixture := range []string{"slot_test_accessor", "slot_test_generic"} {
		dir := fixtureDir("ownership171", fixture)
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
			t.Errorf("%s: want a decline that names the test's reader:\n%s", fixture, rep)
		}
		sites, err := testexec.Command(bin, "slots", "-dir", dir, ".").CombinedOutput()
		if err != nil || strings.Contains(string(sites), "ELIGIBLE") || !strings.Contains(string(sites), "reader_returns_alias") {
			t.Errorf("%s: golife slots must give the answer that golife reuse acts on: %v\n%s", fixture, err, sites)
		}
	}
}

// The control: with every importer and test file loaded, a store whose readers
// only read is rewritten, the program and its tests behave as before, and the
// reuse is real.
func TestSlotReuseControl(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	t.Setenv(slotgen.UnsafeEnv, "1") // slot reuse is switched off (docs/research/171)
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

// slotOrderDefects are programs that read an old slot value after a store
// replaced it. The first four were reported against f3ecd338c, the others were
// found while fixing them. Rewritten, each printed something else.
// put is the store that must decline, use the late read that the decision has to
// name.
var slotOrderDefects = []struct{ fixture, blocker, use string }{
	{"order_stored_value", "surviving_reader", "string(d)"},
	{"order_interior_pointer", "surviving_reader", "*p"},
	{"order_callback", "replacement_order_unknown", "string(old)"},
	{"order_iface_callback", "replacement_order_unknown", "string(old)"},
	{"order_stored_elem", "surviving_reader", "*q"},
	{"order_same_statement", "surviving_reader", "string(old)"},
	{"order_partial_copy", "surviving_reader", "copy(d, o)"},
	{"order_two_stores", "surviving_reader", "d[0]"},
	{"order_method_value", "replacement_order_unknown", "string(o)"},
	{"order_iface_call", "replacement_order_unknown", "string(o)"},
	{"order_sort_callback", "replacement_order_unknown", "string(o)"},
	{"order_json_marshaler", "replacement_order_unknown", "string(o)"},
	{"order_promoted_method", "replacement_order_unknown", "string(o)"},
	{"order_generic", "replacement_order_unknown", "string(o)"},
}

// Issue #171: a value read after the store that replaced it keeps its
// contents, and the record says which read keeps old_value_dead open.
func TestSlotReuseKeepsValuesReadLate(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	t.Setenv(slotgen.UnsafeEnv, "1") // slot reuse is switched off (docs/research/171)
	bin := buildGolife(t)
	for _, tc := range slotOrderDefects {
		t.Run(tc.fixture, func(t *testing.T) {
			t.Parallel()
			dir := fixtureDir("ownership171", tc.fixture)
			decisions := filepath.Join(t.TempDir(), "decisions.json")
			rep, overlay := slotReuse(t, bin, dir, "-decisions="+decisions, ".")
			stock, err := goCmd(t, dir, "run", ".")
			if err != nil || stock == "" {
				t.Fatalf("stock: %v %q", err, stock)
			}
			if overlay != "" {
				if got, err := goCmd(t, dir, "run", "-overlay="+overlay, "."); err != nil || got != stock {
					t.Errorf("rewritten output %q (%v), stock %q", got, err, stock)
				}
			}
			if strings.Contains(rep, "TRANSFORMED") || !strings.Contains(rep, tc.blocker) {
				t.Errorf("want a decline naming %s:\n%s", tc.blocker, rep)
			}
			checkLateRead(t, decisions, dir, tc.blocker, tc.use)
		})
	}
}

// checkLateRead requires every slot record to leave old_value_dead open, with
// the blocker at a line that holds the text use.
func checkLateRead(t *testing.T, file, dir, blocker, use string) {
	t.Helper()
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile(filepath.Join(dir, "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	lines, slots := strings.Split(string(src), "\n"), 0
	for line := range bytes.Lines(raw) {
		var r ownership.Record
		if err := json.Unmarshal(line, &r); err != nil {
			t.Fatalf("%v: %s", err, line)
		}
		if r.Strategy != ownership.Slots {
			continue
		}
		slots++
		named := false
		for _, b := range r.Blockers {
			if id, ok := allocid.ParsePositionString(b.Position); ok && b.Name == blocker && strings.Contains(lines[id.Line-1], use) {
				named = true
			}
		}
		for _, o := range r.Obligations {
			if o.Name == ownership.OldValueDead && o.Status != ownership.Open {
				t.Errorf("%s: old_value_dead is %s", r.SourcePosition, o.Status)
			}
		}
		if r.Decision != "decline" || !named {
			t.Errorf("%s: %s, no %s at %q: %+v", r.SourcePosition, r.Decision, blocker, use, r.Blockers)
		}
	}
	if slots == 0 {
		t.Error("no slot record")
	}
}
