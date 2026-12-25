package tests

import (
	"bufio"
	"fmt"
	"math/rand"
	"net"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// TestVaultCrash kills the example key-value server while clients write and
// compactions run. What was answered must be there afterwards.
func TestVaultCrash(t *testing.T) {
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang is not installed")
	}
	dir := t.TempDir()
	bin, data := filepath.Join(dir, "vault"), filepath.Join(dir, "data")
	if out, err := exec.Command("go", "run", "../cmd/alloyc", "build", "-o", bin, "../examples/vault").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	start := func() (*exec.Cmd, string) {
		cmd := exec.Command(bin, "-dir", data, "-addr", "127.0.0.1:0")
		pipe, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		line, err := bufio.NewReader(pipe).ReadString('\n')
		if err != nil {
			cmd.Process.Kill()
			t.Fatal("the server doesn't start: ", err)
		}
		return cmd, strings.TrimSpace(strings.TrimPrefix(line, "listening on "))
	}
	const clients, keys = 6, 40
	var wrote, tried [clients][keys]int
	for round := 1; round <= 6; round++ {
		cmd, addr := start()
		var wg sync.WaitGroup
		for c := range clients {
			conn, err := net.Dial("tcp", addr)
			if err != nil {
				t.Fatal(err)
			}
			conn.SetDeadline(time.Now().Add(30 * time.Second))
			in := bufio.NewReader(conn)
			ask := func(command string) (string, error) {
				if _, err := fmt.Fprintf(conn, "%s\r\n", command); err != nil {
					return "", err
				}
				line, err := in.ReadString('\n')
				if strings.HasPrefix(line, "$") && !strings.HasPrefix(line, "$-") {
					line, err = in.ReadString('\n')
				}
				return strings.TrimSpace(line), err
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer conn.Close()
				for k := range keys {
					got, err := ask(fmt.Sprintf("GET %d-%d", c, k))
					n := 0
					if got != "$-1" {
						fmt.Sscan(got, &n)
					}
					// A write without an answer may have happened or not.
					if err != nil || n < wrote[c][k] || n > tried[c][k] {
						t.Errorf("round %d: key %d-%d is %q (%v), want %d to %d", round, c, k, got, err, wrote[c][k], tried[c][k])
						return
					}
					wrote[c][k] = n
				}
				for i := 0; ; i++ {
					k := i % keys
					tried[c][k]++
					got, err := ask(fmt.Sprintf("SET %d-%d %d", c, k, tried[c][k]))
					if err != nil {
						return
					}
					if got != "+OK" {
						t.Errorf("SET: %q", got)
						return
					}
					wrote[c][k] = tried[c][k]
					if c == 0 && i%50 == 49 {
						if _, err := ask("COMPACT"); err != nil {
							return
						}
					}
				}
			}()
		}
		time.Sleep(time.Duration(200+rand.Intn(200)) * time.Millisecond)
		sig := syscall.SIGKILL
		if round%3 == 0 {
			sig = syscall.SIGTERM
		}
		cmd.Process.Signal(sig)
		done := make(chan struct{})
		go func() { cmd.Wait(); wg.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(20 * time.Second):
			cmd.Process.Kill()
			t.Fatal("the server doesn't stop")
		}
		if t.Failed() {
			return
		}
	}
}
