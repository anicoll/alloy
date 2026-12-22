package main

import (
	"os"
	"path/filepath"
	"testing"
)

// BenchmarkSelfCoverage runs `golife coverage -reclamation` in this process
// over a small package of the repository. It is not a timing. Issue #128 uses
// it, with -test.memprofile, as a real program whose allocations golife can
// report on: see docs/research/reclamation-128/reproduce.sh.
func BenchmarkSelfCoverage(b *testing.B) {
	out, err := os.Create(filepath.Join(b.TempDir(), "report.txt"))
	if err != nil {
		b.Fatal(err)
	}
	defer out.Close()
	for b.Loop() {
		if code := run([]string{"coverage", "-reclamation", "-dir", filepath.Join("..", "..", "bench", "cliparse"), "."}, out, os.Stderr); code != 0 {
			b.Fatalf("golife exits with %d", code)
		}
	}
}
