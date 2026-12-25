package doc

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStdDocumented(t *testing.T) {
	for _, name := range StdPackages() {
		p, err := Std(name)
		if err != nil {
			t.Fatal(err)
		}
		if p.Doc == "" {
			t.Errorf("package %s has no comment", name)
		}
		for _, s := range p.Symbols {
			if s.Doc == "" {
				t.Errorf("%s:%d: %s.%s has no comment", s.File, s.Line, name, s.Name)
			}
		}
	}
}

func TestStdPages(t *testing.T) {
	check := func(file, want string) {
		t.Helper()
		if os.Getenv("UPDATE") != "" {
			if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte(want), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		got, err := os.ReadFile(file)
		if err != nil || string(got) != want {
			t.Errorf("%s is out of date: run UPDATE=1 go test ./doc", file)
		}
	}
	want, err := StdIndex()
	if err != nil {
		t.Fatal(err)
	}
	check("../docs/std/_index.md", want)
	for _, name := range StdPackages() {
		want, err := Page(name)
		if err != nil {
			t.Fatal(err)
		}
		check(filepath.Join("..", "docs", "std", filepath.FromSlash(name)+".md"), want)
	}
}

func TestLookup(t *testing.T) {
	p, err := Std("strings")
	if err != nil {
		t.Fatal(err)
	}
	text := p.Text(p.Lookup("Builder"))
	for _, want := range []string{"Builder", "WriteString", "appends s"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in:\n%s", want, text)
		}
	}
	if len(p.Lookup("Builder.Len")) != 1 || p.Lookup("nothing") != nil {
		t.Error("Lookup")
	}
}
