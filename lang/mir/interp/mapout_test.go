package interp_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/anicoll/alloy/lang/driver"
	"github.com/anicoll/alloy/lang/mir/interp"
)

// The map library finds its keys under the interpreter as in a program. If it
// did not, the faults of TestMapFaults would sit in code that never runs.
func TestMapFindsKeys(t *testing.T) {
	src := filepath.Join(t.TempDir(), "main.alloy")
	if err := os.WriteFile(src, []byte(`package main

import "fmt"

func main() {
	m := map[int]int{}
	s := map[string]int{}
	for i := 0; i < 100; i++ {
		m[i * 65536] = i
		s[fmt.Sprint("key", i * i * i * i)] = i
	}
	bad := 0
	for i := 0; i < 100; i++ {
		if m.get_or(i * 65536, -1) != i || s.get_or(fmt.Sprint("key", i * i * i * i), -1) != i {
			bad++
		}
		if m.has(i * 65536 + 1) || s.has(fmt.Sprint("no", i)) {
			bad++
		}
	}
	for i := 0; i < 100; i += 2 {
		if m.remove(i * 65536) != Some(i) || s.remove(fmt.Sprint("key", i * i * i * i)) != Some(i) {
			bad++
		}
	}
	for i := 0; i < 100; i++ {
		if m.has(i * 65536) != (i % 2 == 1) || s.has(fmt.Sprint("key", i * i * i * i)) != (i % 2 == 1) {
			bad++
		}
	}
	fmt.Println(bad, len(m), len(s))
}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := driver.MIR(driver.Options{Input: src, NoMIROpt: true})
	if err != nil {
		t.Fatal(err)
	}
	r, err := interp.Run(p, 30_000_000)
	if err != nil {
		t.Fatal(err)
	}
	if r.Stdout != "0 50 50\n" {
		t.Errorf("got %q", r.Stdout)
	}
}
