package driver

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestClangMajor(t *testing.T) {
	tests := []struct {
		out  string
		want int
		ok   bool
	}{
		{"clang version 23.1.5\nTarget: x86_64-pc-linux-gnu\n", 23, true},
		{"Ubuntu clang version 18.1.3 (1ubuntu1)\n", 18, true},
		{"Debian clang version 17.0.6\n", 17, true},
		{"Apple clang version 16.0.0 (clang-1600.0.26.4)\n", 16, true},
		{"clang version 9\n", 9, true},
		{"gcc version 13.2.0\n", 0, false},
		{"", 0, false},
		{"clang 18.1.3\n", 0, false},
	}
	for _, tc := range tests {
		got, ok := clangMajor(tc.out)
		if ok != tc.ok || (ok && got != tc.want) {
			t.Errorf("clangMajor(%q) = %d, %v; want %d, %v", tc.out, got, ok, tc.want, tc.ok)
		}
	}
}

func fakeClang(t *testing.T, out string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "fake-clang")
	script := "#!/bin/sh\necho '" + out + "'\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestNewToolchainRejectsOldClang(t *testing.T) {
	t.Setenv("ALLOYC_CC", fakeClang(t, "clang version 17.0.6"))
	_, err := newToolchain(Options{})
	if err == nil {
		t.Fatal("newToolchain with clang 17 succeeded, want error")
	}
	if !strings.Contains(err.Error(), "18") || !strings.Contains(err.Error(), "ALLOYC_CC") {
		t.Errorf("error %q should say clang 18 or later and name ALLOYC_CC", err)
	}
}

func TestNewToolchainMissingCompiler(t *testing.T) {
	t.Setenv("ALLOYC_CC", "alloyc-no-such-compiler-xyz")
	_, err := newToolchain(Options{})
	if err == nil {
		t.Fatal("newToolchain with missing compiler succeeded, want error")
	}
	if !strings.Contains(err.Error(), "not found") || !strings.Contains(err.Error(), "clang 18") || !strings.Contains(err.Error(), "ALLOYC_CC") {
		t.Errorf("error %q should say not found, need clang 18, and name ALLOYC_CC", err)
	}
}

func TestNewToolchainAcceptsClang18(t *testing.T) {
	t.Setenv("ALLOYC_CC", fakeClang(t, "Ubuntu clang version 18.1.3"))
	tc, err := newToolchain(Options{})
	if err != nil {
		t.Fatalf("newToolchain with clang 18: %v", err)
	}
	if !strings.Contains(tc.version, "18.1.3") {
		t.Errorf("toolchain version = %q, want it to keep the --version output", tc.version)
	}
}
