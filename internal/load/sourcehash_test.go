package load

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func writeFile(t *testing.T, path, text string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// cgo files are generated under GOCACHE, so where the cache lives decides how
// a package's files sort by full path. The hash must not depend on it (#121).
func TestSourceHashIgnoresWhereFilesLive(t *testing.T) {
	root := t.TempDir()
	hash := func(dirA, dirB string) string {
		files := []string{
			writeFile(t, filepath.Join(root, dirA, "a.go"), "package p\n"),
			writeFile(t, filepath.Join(root, dirB, "b.go"), "package p\n\nvar B int\n"),
		}
		slices.Sort(files)
		return (&Program{Facts: map[string]PkgFacts{"p": {Files: files}}}).SourceHash("p")
	}
	if a, b := hash("1", "2"), hash("4", "3"); a == "" || a != b {
		t.Errorf("hashes differ: %q %q", a, b)
	}
}

// The go directive changes what the same files mean.
func TestSourceHashIncludesLanguageVersion(t *testing.T) {
	hash := func(version string) string {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "go.mod"), "module m\n\ngo "+version+"\n")
		file := writeFile(t, filepath.Join(dir, "p", "a.go"), "package p\n")
		return (&Program{Facts: map[string]PkgFacts{"p": {Files: []string{file}}}}).SourceHash("p")
	}
	if a, b := hash("1.21"), hash("1.22"); a == b {
		t.Errorf("go 1.21 and 1.22 share a hash: %q", a)
	}
}
