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
