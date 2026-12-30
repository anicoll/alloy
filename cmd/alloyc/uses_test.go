package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const usesLib = `package lib

import "os"

// Load reads a whole file.
func Load(path string) Result[string] { return os.ReadTextFile(path) }

// Pure counts a list.
func Pure(xs []int) int { return len(xs) }

func Count[T any](xs []T) int { return len(xs) }
`

func TestDocUses(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) string {
		t.Helper()
		file := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return file
	}
	write("lib/lib.alloy", usesLib)
	lib := filepath.Join(dir, "lib")

	text, note, status := output(t, lib)
	if status != 0 || !strings.Contains(text, "Uses (found): files, through os.ReadTextFile") {
		t.Errorf("status %d, no Uses line in\n%s", status, text)
	}
	if !strings.Contains(note, "what these use isn't known, as the package doesn't use them itself: Count\n") {
		t.Errorf("doc didn't print the uses note: %q", note)
	}

	list, note, status := output(t, "-uses", lib)
	if status != 0 || !strings.Contains(list, "Load: files (through os.ReadTextFile)\n") {
		t.Errorf("status %d, got\n%s", status, list)
	}
	if strings.Contains(list, "Pure") {
		t.Errorf("Pure, which uses nothing, is listed:\n%s", list)
	}
	if !strings.Contains(note, "what these use isn't known, as the package doesn't use them itself: Count\n") {
		t.Errorf("no word of Count: %q", note)
	}

	old := write("uses.txt", list)
	if diff, _, status := output(t, "-uses", "-against", old, lib); diff != "" || status != 0 {
		t.Errorf("status %d with no difference:\n%s", status, diff)
	}
	write("lib/lib.alloy", `package lib

// Load reads a whole file.
func Load(path string) Result[string] { return Ok("") }

// Pure counts a list.
func Pure(xs []int) int { return len(xs) }

func Count[T any](xs []T) int { return len(xs) }
`)
	diff, _, status := output(t, "-uses", "-against", old, lib)
	if status != 1 || diff != "- Load: files (through os.ReadTextFile)\n" {
		t.Errorf("status %d with a difference:\n%s", status, diff)
	}

	for _, args := range [][]string{{"-uses", lib, "Load"}, {"-uses", "-against"}, {"-uses", "-all", lib}} {
		if _, note, status := output(t, args...); status != 2 || !strings.Contains(note, "usage:") {
			t.Errorf("%q: status %d, %q", args, status, note)
		}
	}
}

// TestDocUsesGoFuncValue: a function starting a caller-supplied func value
// as a task is unknown, and listing it does not panic in the lends merging.
func TestDocUsesGoFuncValue(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "gofuncval.alloy")
	if err := os.WriteFile(file, []byte("package gofuncval\n\n// GoVal starts a caller-supplied function value as a task.\nfunc GoVal(f func()) { go f() }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	list, note, status := output(t, "-uses", dir)
	if status != 0 {
		t.Fatalf("status %d, stderr %q", status, note)
	}
	if !strings.Contains(list, "GoVal: unknown; more may be used through a function value, an interface, or C code\n") {
		t.Errorf("GoVal not listed unknown:\n%s", list)
	}
}
