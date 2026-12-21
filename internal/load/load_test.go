package load_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/anicoll/alloy/internal/load"
)

func TestLoadFailuresAreErrors(t *testing.T) {
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Dir(filepath.Dir(wd))

	// A nonexistent directory must fail loudly, never analyse an
	// empty/partial world silently.
	if _, err := load.Load(load.Options{Dir: filepath.Join(root, "does", "not", "exist"), Patterns: []string{"."}}); err == nil {
		t.Fatal("nonexistent dir: got nil error, want load failure")
	}
	// A pattern matching nothing must fail loudly.
	if _, err := load.Load(load.Options{Dir: root, Patterns: []string{"./does/not/exist"}}); err == nil {
		t.Fatal("unmatched pattern: got nil error, want load failure")
	}
}

func TestLoadFingerprintStable(t *testing.T) {
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(filepath.Dir(filepath.Dir(wd)), "cmd", "demo")
	a, err := load.Load(load.Options{Dir: dir, Patterns: []string{"."}})
	if err != nil {
		t.Fatal(err)
	}
	b, err := load.Load(load.Options{Dir: dir, Patterns: []string{"."}})
	if err != nil {
		t.Fatal(err)
	}
	if a.Fingerprint != b.Fingerprint {
		t.Fatalf("fingerprints differ across identical loads: %s vs %s", a.Fingerprint, b.Fingerprint)
	}
	if a.Build.GoVersion == "" || a.Build.GOOS == "" || len(a.Build.Packages) == 0 {
		t.Fatalf("build info incomplete: %+v", a.Build)
	}
}

// #92 closeout RPT-012: without module data a root package was classed as
// standard library, so `summaries` printed origin stdlib for application code.
func TestRootPackageIsApplicationWithoutModuleData(t *testing.T) {
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(filepath.Dir(filepath.Dir(wd)), "testdata", "reporting", "clean")
	prog, err := load.Load(load.Options{Dir: dir, Patterns: []string{"."}})
	if err != nil {
		t.Fatal(err)
	}
	root := prog.Packages[0].PkgPath
	if got := prog.OriginOf(root).Class; got != load.OriginApplication {
		t.Errorf("root package %s classed %q, want application", root, got)
	}
	if got := prog.OriginOf("fmt").Class; got != load.OriginStdlib {
		t.Errorf("fmt classed %q, want stdlib", got)
	}
}
