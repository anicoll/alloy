package tests

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// buildAlloy compiles a source text and returns the executable.
func buildAlloy(t *testing.T, source string, flags ...string) string {
	t.Helper()
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang is not installed")
	}
	dir := t.TempDir()
	src, bin := filepath.Join(dir, "p.alloy"), filepath.Join(dir, "p")
	if err := os.WriteFile(src, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	args := append([]string{"run", "../cmd/alloyc", "build", "-o", bin}, flags...)
	if out, err := exec.Command("go", append(args, src)...).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	return bin
}

// A read of a pipe that stays open parks the task, so cancel reaches it.
func TestCancelStdinPipeRead(t *testing.T) {
	bin := buildAlloy(t, `package main

import (
	"fmt"
	"os"
	"time"
)

func main() {
	buf := make([]byte, 100)
	n := os.Stdin.Read(buf).unwrap()
	fmt.Println(string(buf[:n].clone()))
	r := time.WithTimeout(50 * time.Millisecond, func() bool {
		b := make([]byte, 100)
		return os.Stdin.Read(b).is_ok()
	})
	fmt.Println(r.is_err())
}
`)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin)
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	io.WriteString(in, "hello")
	err = cmd.Wait() // the pipe is still open
	if err != nil || out.String() != "hello\ntrue\n" {
		t.Fatalf("err %v, output %q", err, out.String())
	}
}
