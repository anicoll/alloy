package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestLoopInstancesGetDistinctIdentities: independent dynamic instances of
// one static allocation site get distinct identities, each released on its
// own, with no violations.
func TestLoopInstancesGetDistinctIdentities(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs instrumented programs")
	}
	bin := buildGolife(t)
	out := runNative(t, bin, filepath.Join("..", "..", "testdata", "native_loop", "loop_instances"), nil)
	if strings.Contains(out, "LIFETIME VIOLATION") {
		t.Fatalf("expected a clean run:\n%s", out)
	}
	allocs, releases := map[int]bool{}, map[int]bool{}
	for _, e := range parseNativeEventsFull(out) {
		switch e.Kind {
		case "alloc":
			allocs[e.ObjectID] = true
		case "release":
			releases[e.ObjectID] = true
		}
	}
	if len(allocs) != 3 || len(releases) != 3 {
		t.Fatalf("want 3 distinct allocations each released, got allocs=%v releases=%v\n%s", allocs, releases, out)
	}
}

func parseNativeEventsFull(out string) []NativeEvent {
	evs, _ := parseNativeOutput(out)
	return evs
}

// TestRangeOverChannelIsSynchronization: each iteration of a range over a
// channel is a receive.
func TestRangeOverChannelIsSynchronization(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs instrumented programs")
	}
	bin := buildGolife(t)
	root := filepath.Join("..", "..", "testdata", "native_loop")

	clean := runNative(t, bin, filepath.Join(root, "range_chan"), nil)
	if strings.Contains(clean, "LIFETIME VIOLATION") || !strings.Contains(clean, " wait ") {
		t.Fatalf("expected a clean run with receive synchronization:\n%s", clean)
	}
	for _, procs := range []string{"1", "4"} {
		out := runNative(t, bin, filepath.Join(root, "range_chan_late_read"), []string{"GOMAXPROCS=" + procs})
		if !strings.Contains(out, "use_after_free") {
			t.Fatalf("GOMAXPROCS=%s: expected the late read to be reported:\n%s", procs, out)
		}
	}
}
