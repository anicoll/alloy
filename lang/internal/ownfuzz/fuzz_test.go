package main

import (
	"os/exec"
	"testing"
)

// A few fixed seeds; run the command for a real search.
func TestPrograms(t *testing.T) {
	if testing.Short() {
		t.Skip("short")
	}
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang is not installed")
	}
	st, fails := Try(1, 4, 3, t.TempDir(), false, 0)
	for _, f := range fails {
		t.Error(f)
	}
	t.Logf("%+v", st)
}

// What the generator writes is accepted, and the model and the interpreter
// agree, on many more programs than are built.
func TestInterpreted(t *testing.T) {
	seeds := 6
	if testing.Short() {
		seeds = 1
	}
	for seed := range seeds {
		p := Generate(int64(1000+seed), 5)
		Check(p, t.TempDir(), false, false, 0, func(name, src, what string) {
			t.Errorf("seed %d: %s", 1000+seed, what)
		})
	}
}
