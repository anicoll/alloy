package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestNativeRaceIsNeverClean: the tracker hides races, so a run built with
// -race must say so instead of reading as clean (issue #121).
func TestNativeRaceIsNeverClean(t *testing.T) {
	dir := t.TempDir()
	for name, src := range map[string]string{
		"go.mod": "module example.com/racy\n\ngo 1.23\n",
		"main.go": `package main

import "sync"

func main() {
	var wg sync.WaitGroup
	buf := make([]byte, 8)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			buf[0]++
		}()
	}
	wg.Wait()
}
`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	bin := buildGolife(t)
	for name, run := range map[string]struct{ env, args []string }{
		"flag":    {args: []string{"-race"}},
		"GOFLAGS": {env: []string{"GOFLAGS=-race"}},
	} {
		t.Run(name, func(t *testing.T) {
			out := runNative(t, bin, dir, run.env, run.args...)
			if strings.Contains(out, "build failed") {
				t.Skipf("race detector unavailable: %s", out)
			}
			if strings.Contains(out, nativeCleanText) || !strings.Contains(out, "-race cannot find races") {
				t.Fatalf("a race-detector run must report the gap and not read as clean:\n%s", out)
			}
		})
	}
}
