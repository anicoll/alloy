package frontend

import (
	"slices"
	"strings"
	"testing"
)

// Load errors must not name the per-run temp directory (#121, B18).
func TestLoadErrorsOmitTempDir(t *testing.T) {
	src := map[string]string{"main.go": "package main\n\nfunc main() { undefined() }\n"}
	_, a := Translate(src)
	_, b := Translate(src)
	if len(a) == 0 || !slices.Equal(a, b) || strings.Contains(strings.Join(a, "\n"), "go-model-frontend") {
		t.Fatalf("unsupported = %q then %q", a, b)
	}
}
