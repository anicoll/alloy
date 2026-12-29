package doc

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDirTarget(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"f_linux.alloy":        "package foo\n\n// Foo does it.\nfunc Foo() string { return \"linux\" }\n",
		"f_darwin.alloy":       "package foo\n\n// Foo does it.\nfunc Foo() string { return \"darwin\" }\n\n// Bar is darwin only.\nfunc Bar() string { return \"bar\" }\n",
		"g_linux_amd64.alloy":  "package foo\n\n// Qux does it.\nfunc Qux() string { return \"x\" }\n",
		"g_darwin_amd64.alloy": "package foo\n\n// Qux does it.\nfunc Qux() string { return \"x\" }\n",
		"h_linux_arm64.alloy":  "package foo\n\n// OnlyLA is one target.\nfunc OnlyLA() string { return \"la\" }\n",
		"plain.alloy":          "package foo\n\n// Baz is everywhere.\nfunc Baz() string { return \"baz\" }\n",
	}
	for name, src := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	p, err := Dir(dir)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string][]Symbol{}
	for _, s := range p.Symbols {
		byName[s.Name] = append(byName[s.Name], s)
	}
	want := map[string]string{"Foo": "", "Bar": "darwin", "Qux": "amd64", "OnlyLA": "linux/arm64", "Baz": ""}
	for name, target := range want {
		got := byName[name]
		if len(got) != 1 {
			t.Errorf("%s: %d symbols, want 1", name, len(got))
			continue
		}
		if got[0].Target != target {
			t.Errorf("%s: Target %q, want %q", name, got[0].Target, target)
		}
	}
}

func TestStdOSTargetConsts(t *testing.T) {
	p, err := Std("os")
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, s := range p.Symbols {
		if s.Name == "GOOS" || s.Name == "GOARCH" {
			found[s.Name] = true
			if s.Kind != "const" {
				t.Errorf("%s: Kind %q, want const", s.Name, s.Kind)
			}
			if s.Doc == "" {
				t.Errorf("%s: no comment", s.Name)
			}
		}
	}
	if !found["GOOS"] || !found["GOARCH"] {
		t.Errorf("os.GOOS or os.GOARCH missing: %v", found)
	}
}
