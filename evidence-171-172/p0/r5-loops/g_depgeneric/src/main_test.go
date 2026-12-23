package main

import (
	"os"
	"os/exec"
	"testing"
)

func TestMain(m *testing.M) {
	if os.Getenv("CHILD") != "" {
		main()
		return
	}
	os.Exit(m.Run())
}

func TestOut(t *testing.T) {
	c := exec.Command(os.Args[0])
	c.Env = append(os.Environ(), "CHILD=1")
	b, _ := c.CombinedOutput()
	want, _ := os.ReadFile("../stock.txt")
	if string(b) != string(want) {
		t.Fatalf("got %s", b)
	}
}
