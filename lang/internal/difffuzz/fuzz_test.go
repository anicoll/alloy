package main

import (
	"os/exec"
	"testing"
)

// A few fixed seeds; run the command for a real search.
func TestGeneratedPrograms(t *testing.T) {
	if testing.Short() {
		t.Skip("short")
	}
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang is not installed")
	}
	for seed := int64(3); seed <= 4; seed++ {
		if f := Compare(Generate(seed, 6), t.TempDir(), Config{Opts: []int{0, 3}, CPU: "baseline"}); f != nil {
			t.Errorf("seed %d: %s\n%.2000s", seed, f.Class, f.Detail)
		}
	}
}
