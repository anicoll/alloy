package coverage

import "testing"

// TestResolveDiagnosticPathsFailsClosed: an unplaceable heap diagnostic
// must not be dropped, which would read as "stack-kept".
func TestResolveDiagnosticPathsFailsClosed(t *testing.T) {
	dirs := map[string]string{"example.com/m": "/m"}
	heap := []EscapeDiagnostic{{File: "x.go", Path: "other/x.go", Line: 1, Col: 1, Kind: EscapeHeap}}
	if _, err := resolveDiagnosticPaths(heap, dirs); err == nil {
		t.Fatal("unmapped heap diagnostic accepted")
	}
}
