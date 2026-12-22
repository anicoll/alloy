package coverage

import "testing"

// TestResolveDiagnosticPathsFailsClosed: an unplaceable heap diagnostic
// must not be dropped, which would read as "stack-kept".
func TestResolveDiagnosticPathsFailsClosed(t *testing.T) {
	dirs := map[string]string{"example.com/m": "/m"}
	own := map[string]string{"./f.go": "/m/f/f.go"}
	for _, tc := range []struct {
		path string
		own  map[string]string
	}{
		{"other/x.go", nil},
		// Files named from another directory: relative to which one?
		{"./gram.y", own},
	} {
		heap := []EscapeDiagnostic{{Path: tc.path, Line: 1, Col: 1, Kind: EscapeHeap}}
		if _, err := resolveDiagnosticPaths(heap, dirs, tc.own, "/m"); err == nil {
			t.Errorf("unmapped heap diagnostic %s accepted", tc.path)
		}
	}
}
