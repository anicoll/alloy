// Package bench_test tests bench/reproduce.sh with stub tools.
package bench_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A fake `go` on PATH hands reproduce.sh a stub golife and stub workload. The
// stub's `run` prints NATIVE_JSON and exits NATIVE_EXIT.
const fakeGo = `#!/usr/bin/env bash
if [ "$1" = build ]; then
  while [ $# -gt 0 ]; do
    if [ "$1" = -o ]; then cp "$STUB" "$2"; exit 0; fi
    shift
  done
fi
exit 0
`

const stubTool = `#!/usr/bin/env bash
if [ "$1" = run ]; then
  printf '%s' "$NATIVE_JSON"
  exit "$NATIVE_EXIT"
fi
echo stub
`

// #121 R9: a failed native run must be marked in coverage-native.txt, with its
// exit code and violation count, whatever the report says about completeness.
func TestReproduceMarksFailedNativeRun(t *testing.T) {
	for _, tool := range []string{"bash", "python3", "timeout"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " not available")
		}
	}
	for _, tc := range []struct {
		name, json, exit string
		want             []string
	}{
		{"nonzero program, no gaps", `{"complete":false,"coverage_gaps":0,"violations":0}`, "1",
			[]string{"FAILED", "INCOMPLETE", "exit 1", "0 violation(s)"}},
		{"violations, complete report", `{"complete":true,"coverage_gaps":0,"violations":2}`, "1",
			[]string{"FAILED", "exit 1", "2 violation(s)"}},
		{"no report", ``, "2", []string{"FAILED", "INCOMPLETE", "exit 2", "unknown violation"}},
		{"gaps only", `{"complete":false,"coverage_gaps":3,"violations":0}`, "0", []string{"INCOMPLETE: 3 gaps"}},
		{"clean", `{"complete":true,"coverage_gaps":0,"violations":0}`, "0", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			bin, out := filepath.Join(dir, "bin"), filepath.Join(dir, "out")
			if err := os.Mkdir(bin, 0o755); err != nil {
				t.Fatal(err)
			}
			for name, body := range map[string]string{"go": fakeGo, "stub": stubTool} {
				if err := os.WriteFile(filepath.Join(bin, name), []byte(body), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			cmd := exec.Command("bash", "reproduce.sh", "reusebuf", "1", out)
			cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
				"STUB="+filepath.Join(bin, "stub"), "NATIVE_JSON="+tc.json, "NATIVE_EXIT="+tc.exit)
			if log, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("reproduce.sh: %v\n%s", err, log)
			}
			b, _ := os.ReadFile(filepath.Join(out, "coverage-native.txt"))
			got := string(b)
			for _, w := range tc.want {
				if !strings.Contains(got, w) {
					t.Errorf("coverage-native.txt lacks %q:\n%s", w, got)
				}
			}
			if tc.want == nil && (strings.Contains(got, "FAILED") || strings.Contains(got, "INCOMPLETE")) {
				t.Errorf("clean run marked:\n%s", got)
			}
		})
	}
}
