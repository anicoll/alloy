package reuse

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The builtin clear came with Go 1.21. In a module of an older version only
// what needs it declines: slices, and records with a kept field.
func TestTypedReuseWithoutClear(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	dir := writeModule(t, typedProgram)
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module reusecase\n\ngo 1.20\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	res, _ := typedRewrite(t, dir, "decoder_no_retain")
	for _, c := range []struct {
		fn, shape string
		rewritten bool
	}{{"DecodeReader", "record", false}, {"TypedSlices", "slice", false}, {"DecodeNilCheck", "record", true}} {
		s := typedSite(res, c.fn, c.shape)
		if s == nil || s.Transformed != c.rewritten || !c.rewritten && !strings.HasPrefix(s.Reason, "go_version_without_clear:") {
			t.Errorf("%s: %+v, want rewritten %v", c.fn, s, c.rewritten)
		}
	}
	stock := runProgram(t, dir, "")
	rewritten := runProgram(t, dir, overlayFor(t, res))
	strip := func(out string) string { // the allocation counts are meant to differ
		var keep []string
		for _, l := range strings.Split(out, "\n") {
			if !strings.HasPrefix(l, "allocs") {
				keep = append(keep, l)
			}
		}
		return strings.Join(keep, "\n")
	}
	if strip(stock) != strip(rewritten) {
		t.Errorf("output differs:\n%.600s\n%.600s", stock, rewritten)
	}
}
