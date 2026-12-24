package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func reuseCheck(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	dir := t.TempDir()
	files := [2]*os.File{}
	for i, name := range []string{"out", "err"} {
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		files[i] = f
	}
	code := run(context.Background(), append([]string{"reuse-check"}, args...), files[0], files[1])
	var text [2]string
	for i, f := range files {
		b, err := os.ReadFile(f.Name())
		if err != nil {
			t.Fatal(err)
		}
		text[i] = string(b)
	}
	return code, text[0], text[1]
}

func TestReuseCheck(t *testing.T) {
	const cases = "../../internal/reusecheck/testdata/cases"
	possible := t.TempDir()
	for name, text := range map[string]string{"go.mod": "module p\n\ngo 1.24\n", "p.go": `package p

import "sync"

var pool = sync.Pool{New: func() any { return new([64]byte) }}

func f(done bool) byte {
	b := pool.Get().(*[64]byte)
	if done {
		pool.Put(b)
	}
	return b[0]
}
`} {
		if err := os.WriteFile(filepath.Join(possible, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		name   string
		args   []string
		code   int
		result string
		shown  int
	}{
		{"definite", []string{"-dir=" + cases, "./uap_direct"}, 1, "findings", 1},
		{"correct", []string{"-dir=" + cases, "./uap_direct_ok"}, 0, "no_findings", 0},
		{"possible is hidden", []string{"-dir=" + possible, "."}, 0, "possible_findings_only", 0},
		{"possible is shown", []string{"-possible", "-dir=" + possible, "."}, 0, "possible_findings_only", 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			code, out, errs := reuseCheck(t, append([]string{"-format=json"}, c.args...)...)
			var rep struct {
				Result   string `json:"result"`
				Findings []any  `json:"findings"`
				Possible int    `json:"possible_findings"`
			}
			if err := json.Unmarshal([]byte(out), &rep); err != nil {
				t.Fatalf("%v: %s", err, errs)
			}
			if code != c.code || rep.Result != c.result || rep.Findings == nil || len(rep.Findings) != c.shown {
				t.Errorf("exit %d, result %s, %d findings; want %d, %s, %d", code, rep.Result, len(rep.Findings), c.code, c.result, c.shown)
			}
			if (c.result == "possible_findings_only") != (rep.Possible > 0) {
				t.Errorf("%d possible findings counted", rep.Possible)
			}
		})
	}
	code, out, _ := reuseCheck(t, "-dir="+possible, ".")
	if code != 0 || !strings.Contains(out, "0 definite, 1 possible") || !strings.Contains(out, "-possible shows them") {
		t.Errorf("exit %d, the text does not say that a finding is hidden:\n%s", code, out)
	}
	if code, _, errs := reuseCheck(t, "-dir="+possible, "./missing"); code != 2 || errs == "" {
		t.Errorf("a pattern without packages: exit %d, stderr %q", code, errs)
	}
}
