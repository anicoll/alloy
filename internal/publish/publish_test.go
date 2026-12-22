package publish

import (
	"bytes"
	"testing"
)

func TestJSON(t *testing.T) {
	var b bytes.Buffer
	err := JSON(&b, map[string]string{
		"id":      "p.f#alloc1@/w/m/a.go:1:2",
		"detail":  "used at /w/m/sub/b.go:3 and /go/src/fmt/print.go:4",
		"overlay": "/w/m/out/overlay.json",
		"sibling": "/w/mother/a.go",
	}, "/w/m", "/w/m/out/overlay.json")
	if err != nil {
		t.Fatal(err)
	}
	want := `{
  "detail": "used at sub/b.go:3 and /go/src/fmt/print.go:4",
  "id": "p.f#alloc1@a.go:1:2",
  "overlay": "/w/m/out/overlay.json",
  "sibling": "/w/mother/a.go"
}
`
	if b.String() != want {
		t.Fatalf("got %s", b.String())
	}
}

// Only paths are rewritten: the root also occurs inside package paths and
// other roots' paths, and in text that must stay byte for byte.
func TestJSONLeavesNonPathsAlone(t *testing.T) {
	for name, in := range map[string]map[string]string{
		"package path":    {"id": "acme.io/mono/src/svc.f"},
		"mid-path":        {"position": "/usr/lib/go/src/fmt/print.go:4:2"},
		"not a Go file":   {"detail": "watches /src/data for changes"},
		"quoted constant": {"detail": `value "/src/a.go":string`},
		"diff":            {"diff": "--- a.go\n+\tconst p = /src/a.go:1\n"},
		"program output":  {"output": "panic at /src/a.go:1"},
	} {
		t.Run(name, func(t *testing.T) {
			var got, want bytes.Buffer
			if err := JSON(&got, in, "/src"); err != nil {
				t.Fatal(err)
			}
			if err := JSON(&want, in, ""); err != nil {
				t.Fatal(err)
			}
			if got.String() != want.String() {
				t.Fatalf("rewritten: %s", got.String())
			}
		})
	}
}
