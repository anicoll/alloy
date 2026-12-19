package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/provenance"
)

func runProv(t *testing.T, args ...string) (string, int) {
	t.Helper()
	out, err := os.CreateTemp(t.TempDir(), "out")
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	code := runProvenance(args, out, out)
	b, _ := os.ReadFile(out.Name())
	return string(b), code
}

func TestProvenanceJSONIsDeterministicAndRelative(t *testing.T) {
	a, code := runProv(t, "-format=json", "-dir", "../../testdata/provenance", ".")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, a)
	}
	b, _ := runProv(t, "-format=json", "-dir", "../../testdata/provenance", ".")
	if a != b {
		t.Error("two runs differ")
	}
	if strings.Contains(a, "/home/") || strings.Contains(a, "/tmp/") {
		t.Error("positions must not contain absolute paths")
	}
	var rep provenance.Report
	if err := json.Unmarshal([]byte(a), &rep); err != nil {
		t.Fatal(err)
	}
	if rep.Summary.Sites != 6 || rep.Summary.Resolved != 4 || rep.Summary.Unresolved != 2 {
		t.Errorf("summary %+v", rep.Summary)
	}
}

func TestProvenanceTextNamesUnresolvedReasons(t *testing.T) {
	out, code := runProv(t, "-dir", "../../testdata/provenance", ".")
	if code != 0 || !strings.Contains(out, "UNRESOLVED") || !strings.Contains(out, "not a pointer of a known type") {
		t.Errorf("exit %d\n%s", code, out)
	}
	if _, code := runProv(t, "-format=xml"); code != 2 {
		t.Errorf("a bad format must exit 2, got %d", code)
	}
}
