package tests

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// A type's own clone can be called by other packages, like the generated one.
func TestCloneOfAnotherPackage(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{
		"main.alloy": `package main

import (
	"fmt"
	"./handle"
)

type pair struct {
	a handle.Handle
	n int
}

func main() {
	h := handle.New(1)
	p := pair{a: h.clone(), n: 5}
	fmt.Println(p.clone().a.N(), p.a.N(), h.N())
}
`,
		"handle/handle.alloy": `package handle

type Handle struct {
	n int
}

func New(n int) Handle { return Handle{n: n} }

func (h Handle) N() int { return h.n }

func (h Handle) clone() Handle { return Handle{n: h.n + 10} }

func (h mut Handle) drop() { h.n = 0 }
`,
	} {
		file := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang is not installed")
	}
	out, err := exec.Command("go", "run", "../cmd/alloyc", "run", dir).CombinedOutput()
	if err != nil || string(out) != "21 11 1\n" {
		t.Errorf("%v: %s", err, out)
	}
}
