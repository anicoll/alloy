package driver

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ReportUses looks at every target, so a use in a file for another
// system than this machine's is still reported.
func TestReportUsesAllTargets(t *testing.T) {
	root := t.TempDir()
	app := filepath.Join(root, "app")
	dep := filepath.Join(root, "dep")
	write := func(dir string, files map[string]string) {
		t.Helper()
		for name, src := range files {
			name = filepath.Join(dir, name)
			if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(name, []byte(src), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	write(app, map[string]string{
		"alloy.mod":  "module example.com/ann/app\n\nrequire example.com/bob/dep v1.0.0\n\nreplace example.com/bob/dep => ../dep\n",
		"main.alloy": "package main\n\nfunc main() {}\n",
	})
	write(dep, map[string]string{
		"alloy.mod":        "module example.com/bob/dep\n",
		"dep.alloy":        "package dep\n\nfunc F() {}\n",
		"dep_linux.alloy":  "package dep\n\nimport \"os\"\n\nfunc L() { _ = os.ReadFile(\"x\") }\n",
		"dep_darwin.alloy": "package dep\n\nimport \"net\"\n\nfunc D() { _ = net.LookupHost(\"x\") }\n",
	})
	var buf strings.Builder
	if err := ReportUses(app, "example.com/bob/dep", &buf); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{"uses files", "os.ReadFile", "uses net", "net.LookupHost"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
}
