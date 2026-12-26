package tests

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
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
	switch v := os.Getenv("ALLOY_SANITIZE"); v {
	case "", "0":
	case "1":
		flags = append(flags, "--sanitize", "-g")
	default:
		flags = append(flags, "--sanitize="+v, "-g")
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

const idleServer = `package main

import (
	"fmt"
	"http"
	"net"
	"time"
)

func main() Result[void] {
	s := http.NewServer()
	s.IdleTimeout = 5 * time.Minute
	s.Handle("GET /", func(r http.Request, w mut http.ResponseWriter) Result[void] {
		w.WriteString("ok")
		return Ok()
	})
	l := net.Listen("tcp", "127.0.0.1:0")?
	fmt.Println(l.Addr())
	buf := make([]byte, 1)
	stop := make(chan bool, 1)
	scope {
		t := go s.ServeUntil(l, stop)
		// Standard input closing is the signal to stop.
		for os.Stdin.Read(buf)? > 0 {
		}
		stop <- true
		t.wait()?
	}
	fmt.Println("stopped")
	return Ok()
}
`

// Ten thousand connections, each a task, all idle but answering when asked.
func TestManyIdleConnections(t *testing.T) {
	if testing.Short() {
		t.Skip("short")
	}
	conns := 10000
	if v := os.Getenv("ALLOY_SANITIZE"); v != "" && v != "0" {
		conns = 500
	}
	var lim syscall.Rlimit
	if syscall.Getrlimit(syscall.RLIMIT_NOFILE, &lim) != nil || lim.Max < uint64(conns+200) {
		t.Skip("the file descriptor limit is too low")
	}
	bin := buildAlloy(t, strings.Replace(idleServer, `"net"`, "\"net\"\n\t\"os\"", 1))
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin)
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Kill()
	out := bufio.NewReader(pipe)
	addr, err := out.ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	addr = strings.TrimSpace(addr)

	// Resident memory and page tables in KiB, 0 where there is no /proc.
	memory := func() (kb int) {
		b, _ := os.ReadFile(fmt.Sprintf("/proc/%d/status", cmd.Process.Pid))
		for _, l := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(l, "VmRSS:") || strings.HasPrefix(l, "VmPTE:") {
				var n int
				fmt.Sscan(strings.SplitN(l, ":", 2)[1], &n)
				kb += n
			}
		}
		return kb
	}
	before := memory()
	open := make([]net.Conn, conns)
	for i := range open {
		c, err := net.DialTimeout("tcp", addr, 10*time.Second)
		if err != nil {
			t.Fatalf("connection %d: %v", i, err)
		}
		defer c.Close()
		open[i] = c
	}
	ask := func(i int) {
		c := open[i]
		c.SetDeadline(time.Now().Add(20 * time.Second))
		if _, err := io.WriteString(c, "GET / HTTP/1.1\r\nHost: x\r\n\r\n"); err != nil {
			t.Fatalf("connection %d: %v", i, err)
		}
		r, err := http.ReadResponse(bufio.NewReader(c), nil)
		if err != nil {
			t.Fatalf("connection %d: %v", i, err)
		}
		body, err := io.ReadAll(r.Body)
		if err != nil || string(body) != "ok" {
			t.Fatalf("connection %d: %q %v", i, body, err)
		}
	}
	for i := 0; i < conns; i += 1 {
		ask(i)
	}
	// The stack of a connection's task must fit in one page of 4 KiB, whatever
	// the deepest call of the request: it stays resident while the task waits.
	if after := memory(); after > 0 && os.Getpagesize() == 4096 && conns == 10000 {
		each := float64(after-before) / float64(conns)
		t.Logf("%.1f KiB for each idle connection", each)
		if each > 12 {
			t.Errorf("an idle connection holds %.1f KiB, want about 10", each)
		}
	}
	in.Close()
	rest, _ := io.ReadAll(out)
	if err := cmd.Wait(); err != nil || string(rest) != "stopped\n" {
		t.Fatalf("shutdown: %v %q", err, rest)
	}
}

// The two HTTP examples, against each other.
func TestExampleServerAndClient(t *testing.T) {
	build := func(name string) string {
		src, err := os.ReadFile("../examples/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return buildAlloy(t, string(src))
	}
	server, fetch := build("restkv.alloy"), build("fetch.alloy")
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, server, "-addr", "127.0.0.1:0")
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Kill()
	out := bufio.NewReader(pipe)
	line, err := out.ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	base := "http://" + strings.TrimSpace(strings.TrimPrefix(line, "listening on "))
	run := func(wantCode int, want string, args ...string) {
		t.Helper()
		stdout, stderr, code := command(".", "", 30*time.Second, fetch, args...)
		if code != wantCode || !strings.Contains(stdout+stderr, want) {
			t.Errorf("fetch %v: status %d, want %d with %q\n%s%s", args, code, wantCode, want, stdout, stderr)
		}
	}
	run(0, "201 Created", "-i", "-X", "PUT", "-d", "Ann", base+"/keys/name")
	run(0, "", "-X", "PUT", "-d", "36", base+"/keys/age")
	run(0, "Annage\nname\n", base+"/keys/name", base+"/keys")
	run(0, "", "-X", "DELETE", base+"/keys/age")
	run(1, "404: no such key", base+"/keys/age")
	run(1, "https://", "https://127.0.0.1:1/")
	run(0, "stopping", "-X", "POST", base+"/shutdown")
	rest, _ := io.ReadAll(out)
	if err := cmd.Wait(); err != nil || string(rest) != "stopped\n" {
		t.Fatalf("shutdown: %v %q", err, rest)
	}
}
