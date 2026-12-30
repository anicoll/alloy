package driver

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// x*(x+1) is even for every x, sign aside and wrapping included, so its
// division by 2 is a shift. x*(x+2) is not always even and keeps the
// division.
func TestEvenDivide(t *testing.T) {
	seg := func(out, sym string) string {
		t.Helper()
		_, rest, ok := strings.Cut(out, "fn "+sym+"(")
		if !ok {
			return ""
		}
		body, _, _ := strings.Cut(rest, "\n}")
		return body
	}
	mirOpt := func(src string) string {
		t.Helper()
		file := filepath.Join(t.TempDir(), "p.alloy")
		if err := os.WriteFile(file, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		var out, errs bytes.Buffer
		if err := Build(Options{Input: file, Opt: 3, Emit: "mir-opt", Stdout: &out, Stderr: &errs}); err != nil {
			t.Fatalf("%v\n%s", err, errs.String())
		}
		return out.String()
	}

	src := `package main

import "fmt"

func tri(x int) int { return x * (x + 1) / 2 }

func main() {
	xs := []int{-7, -1, 0, 1, 2, 3037000500}
	for _, x := range xs {
		fmt.Println(tri(x))
	}
}
`
	body := seg(mirOpt(src), "main.tri")
	if body == "" {
		t.Fatal("tri was not kept")
	}
	if !strings.Contains(body, ">> 1") || strings.Contains(body, "/ 2") {
		t.Errorf("tri(x) = x*(x+1)/2 should become >> 1:\n%s", body)
	}
	odd := strings.Replace(src, "x + 1", "x + 2", 1)
	body = seg(mirOpt(odd), "main.tri")
	if body == "" {
		t.Fatal("tri was not kept")
	}
	if !strings.Contains(body, "/ 2") || strings.Contains(body, ">>") {
		t.Errorf("tri(x) = x*(x+2)/2 must keep its division:\n%s", body)
	}

	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("no clang")
	}
	dir := t.TempDir()
	file, out := filepath.Join(dir, "p.alloy"), filepath.Join(dir, "p")
	if err := os.WriteFile(file, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	var errs bytes.Buffer
	if err := Build(Options{Input: file, Out: out, Opt: 3, Stderr: &errs}); err != nil {
		t.Fatalf("%v\n%s", err, errs.String())
	}
	b, err := exec.Command(out).Output()
	if err != nil {
		t.Fatal(err)
	}
	var want strings.Builder
	for _, x := range []int64{-7, -1, 0, 1, 2, 3037000500} {
		fmt.Fprintf(&want, "%d\n", x*(x+1)/2)
	}
	if string(b) != want.String() {
		t.Errorf("tri values:\ngot  %q\nwant %q", b, want.String())
	}
}
