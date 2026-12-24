package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The reports cover a method that is only called through an interface, and the
// rewrites do not (#187).
func TestReportsCoverMethodsWithoutStaticCaller(t *testing.T) {
	dir := t.TempDir()
	for name, src := range map[string]string{"go.mod": "module example.com/m\n\ngo 1.24\n", "main.go": `package main

import "fmt"

type summer interface{ sum(msgs [][]byte) int }

type t struct{}

func (t) sum(msgs [][]byte) int {
	total := 0
	for _, m := range msgs {
		b := make([]byte, len(m))
		copy(b, m)
		for _, c := range b {
			total += int(c)
		}
	}
	return total
}

var s summer = t{}

func main() { fmt.Println(s.sum([][]byte{[]byte("hello")})) }
`} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	golife := func(args ...string) string {
		t.Helper()
		out, err := os.CreateTemp(t.TempDir(), "out")
		if err != nil {
			t.Fatal(err)
		}
		defer out.Close()
		if code := run(append(args, "-dir="+dir, "."), out, os.Stderr); code != 0 {
			t.Fatalf("golife %v exits %d", args, code)
		}
		data, err := os.ReadFile(out.Name())
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	const site = "t).sum#alloc1@main.go:12:12"
	for _, cmd := range []string{"analyse", "coverage"} {
		if !strings.Contains(golife(cmd, "-format=json"), site) {
			t.Errorf("%s does not list the site", cmd)
		}
	}
	var rep struct {
		SitesByCategory map[string]int `json:"sites_by_category"`
	}
	if err := json.Unmarshal([]byte(golife("coverage", "-transform", "-format=json")), &rep); err != nil {
		t.Fatal(err)
	}
	if n := rep.SitesByCategory["transformed"]; n != 0 {
		t.Errorf("coverage counts %d rewritten sites, and golife reuse rewrites none", n)
	}
	if out := golife("analyse", "-format=json", "-include=fmt"); strings.Contains(out, "unicode.init") {
		t.Error("-include=fmt brings in the initialisers of other packages")
	}
}
