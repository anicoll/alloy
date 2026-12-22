package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Two copies of one module in different directories give identical bytes,
// with no checkout path in them (#121, B20).
func TestReportsDoNotDependOnCheckoutDirectory(t *testing.T) {
	commands := map[string]func([]string, *os.File, *os.File) int{
		"analyse":  runAnalyse,
		"reclaim":  runReclaim,
		"regions":  runRegions,
		"coverage": runCoverage,
	}
	dirs := []string{t.TempDir(), t.TempDir()}
	for _, dir := range dirs {
		if err := os.CopyFS(dir, os.DirFS("../../testdata/worker_pool")); err != nil {
			t.Fatal(err)
		}
	}
	for name, command := range commands {
		var got [2]string
		for i, dir := range dirs {
			out, err := os.Create(filepath.Join(t.TempDir(), "out"))
			if err != nil {
				t.Fatal(err)
			}
			code := command([]string{"-format=json", "-dir", dir, "."}, out, out)
			b, err := os.ReadFile(out.Name())
			out.Close()
			if err != nil || code != 0 {
				t.Fatalf("%s: exit %d, %v: %s", name, code, err, b)
			}
			got[i] = string(b)
			if strings.Contains(got[i], dir) {
				t.Errorf("%s output names the checkout directory", name)
			}
		}
		if got[0] != got[1] {
			t.Errorf("%s output differs between two copies", name)
		}
	}
}
