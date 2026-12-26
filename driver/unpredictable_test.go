package driver

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The hint has to reach LLVM on the branch itself, through ! and && too.
func TestUnpredictable(t *testing.T) {
	for _, c := range []struct {
		name, body string
		marks      int
	}{
		{"plain", "if a < b { return 1 }\n\treturn 2", 0},
		{"if", "if unpredictable(a < b) { return 1 }\n\treturn 2", 1},
		{"not", "if !unpredictable(a < b) { return 1 }\n\treturn 2", 1},
		{"not inside", "if unpredictable(!(a < b)) { return 1 }\n\treturn 2", 1},
		{"and", "if unpredictable(a < b && a > 3) { return 1 }\n\treturn 2", 2},
		{"a panic in one arm", "if unpredictable(a < b) { panic(\"x\") }\n\treturn 2", 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "p.alloy")
			src := "package main\n\nfunc f(a int, b int) int {\n\t" + c.body + "\n}\n\nfunc main() { g := f; _ = g }\n"
			if err := os.WriteFile(file, []byte(strings.ReplaceAll(src, "; ", "\n")), 0o644); err != nil {
				t.Fatal(err)
			}
			var out, errs bytes.Buffer
			if err := Build(Options{Input: file, Opt: 3, Emit: "llvm", Stdout: &out, Stderr: &errs}); err != nil {
				t.Fatalf("%v\n%s", err, errs.String())
			}
			_, body, ok := strings.Cut(out.String(), `@"al.main.f"(`)
			if !ok {
				t.Fatalf("no function f in\n%s", out.String())
			}
			body, _, _ = strings.Cut(body, "\n}")
			if n := strings.Count(body, "!unpredictable"); n != c.marks {
				t.Errorf("%d branches marked, want %d:\n%s", n, c.marks, body)
			}
			if c.marks > 0 && strings.Contains(body, "!prof") {
				t.Errorf("a branch is marked as likely:\n%s", body)
			}
		})
	}
}
