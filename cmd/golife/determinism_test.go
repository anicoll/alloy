package main

import (
	"os"
	"testing"
)

// Repeated runs over one tree must give identical bytes (#121, B18). Map
// iteration order is randomised per range, so in-process repeats see it.
func TestRepeatedAnalysisIsDeterministic(t *testing.T) {
	commands := map[string]func([]string, *os.File, *os.File) int{
		"analyse": runAnalyse,
		"reclaim": runReclaim,
	}
	for _, target := range [][]string{
		{"-dir", "../../testdata/compiler_native133", "./goroutines"},
		{"-dir", "../../testdata/worker_pool", "."},
		{"-dir", "../..", "./testdata/adversarial/..."},
	} {
		for name, command := range commands {
			args := append([]string{"-format=json"}, target...)
			var first string
			for i := range 4 {
				out, err := os.CreateTemp(t.TempDir(), "out")
				if err != nil {
					t.Fatal(err)
				}
				code := command(args, out, out)
				b, err := os.ReadFile(out.Name())
				out.Close()
				if err != nil || code != 0 {
					t.Fatalf("%s %v: exit %d, %v: %s", name, target, code, err, b)
				}
				if i == 0 {
					first = string(b)
				} else if string(b) != first {
					t.Fatalf("%s %v: run %d differs from the first", name, target, i+1)
				}
			}
		}
	}
}
