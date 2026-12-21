package main

import (
	"encoding/json"
	"github.com/anicoll/alloy/internal/testexec"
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

// End to end: a real exact profile of repeated decodes, the walk of the last
// value, and the static sites of the program that produced them.
func TestProvenanceProfileJoin(t *testing.T) {
	dir := t.TempDir()
	prof, walk := dir+"/p.prof", dir+"/w.json"
	cmd := testexec.Command("go", "run", "../../bench/provdecode", "-shape=post", "-ops=300", "-memprofile="+prof, "-ownership-out="+walk)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("provdecode: %v\n%s", err, out)
	}
	out, code := runProv(t, "-format=json", "-dir", "../../bench/provdecode", "-profile", prof, "-retained", walk, ".")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	var rep provenance.ProfileReport
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatal(err)
	}
	if !rep.Supported || rep.Ops != 300 || rep.AttributedBytes*2 < rep.TotalBytes {
		t.Errorf("most bytes must be attributed under the running toolchain: %+v", rep.Classes)
	}
	var joined bool
	for _, r := range rep.Rows {
		if strings.HasPrefix(r.Site, "decodePost@") && r.Mechanism == provenance.MechSliceGrowth {
			joined = true
		}
	}
	if !joined {
		t.Error("slice growth must join the decodePost site")
	}
	if rep.Classes[provenance.OwnDependencyTemporary] == 0 || rep.Classes[provenance.OwnCallerField] == 0 {
		t.Errorf("classes %v", rep.Classes)
	}
	text, _ := runProv(t, "-dir", "../../bench/provdecode", "-profile", prof, "-retained", walk, "-go-version=go1.17.1", ".")
	if !strings.Contains(text, "supported=false") || !strings.Contains(text, "outside its verified versions") {
		t.Errorf("an unverified toolchain must be reported unknown:\n%s", text)
	}
}
