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
	"strings"
	"sync"
	"testing"
	"time"
)

const panicServer = `package main

import (
	"fmt"
	"http"
	"net"
	"os"
	"sync"
	"time"
)

type State struct {
	list  Mutex[[]string]
	table sync.RWMutex[[]int]
	seen  sync.RWMutex[[]int]
	one   sync.Semaphore
	never chan int
}

type Noisy struct {
	name string
}

func (n mut Noisy) drop() {
	fmt.Println("dropped", n.name)
}

func at(xs []int, i int) int {
	return xs[i]
}

func slow(xs []int, never chan int) int {
	n := match <-never {
		Some(v) => v
		None => 0
	} // None once it is cancelled
	return n + len(xs)
}

func deeper(xs []int, never chan int) int {
	scope {
		_ = go slow(xs, never)
		_ = go at(xs, 99)
		_ = <-never
	}
	return 1
}

func locker(s Shared[State]) int {
	return s.get().list.with(func(l mut []string) int { return len(l) })
}

func numbers(xs []int) Gen[int] {
	ys := xs.clone()
	return gen(own func(yield func(own int) bool) {
		for i := 0; ; i++ {
			if !yield(ys[i]) {
				return
			}
		}
	})
}

type H = func(http.Request, mut http.ResponseWriter) Result[void]

func main() Result[void] {
	st := shared(State{
		list:  mutex([]string{"a", "b"}),
		table: sync.NewRWMutex([]int{1, 2}),
		seen:  sync.NewRWMutex([]int{1, 2}),
		one:   sync.NewSemaphore(1),
		never: make(chan int),
	})
	s := http.NewServer()
	s.ContainPanics = true
	s.Compress = true
	s.Handle("GET /ok", own func(r http.Request, w mut http.ResponseWriter) Result[void] {
		w.WriteString("fine")
		return Ok()
	})
	s.Handle("GET /index", own func(r http.Request, w mut http.ResponseWriter) Result[void] {
		n := Noisy{name: "in the handler"}
		w.SetHeader("X-Lost", n.name)
		w.WriteString("lost")
		xs := []int{1, 2, 3}
		w.WriteString(fmt.Sprint(at(xs, len(r.Path))))
		return Ok()
	})
	s.Handle("GET /late", own func(r http.Request, w mut http.ResponseWriter) Result[void] {
		w.WriteString("some")
		w.Flush()?
		panic("late")
	})
	s.Handle("GET /zipped", own func(r http.Request, w mut http.ResponseWriter) Result[void] {
		w.SetHeader("Content-Type", "text/plain")
		w.WriteString("some")
		w.Flush()?
		w.WriteString("more")
		panic("while compressing")
	})
	s.Handle("GET /task", own func(r http.Request, w mut http.ResponseWriter) Result[void] {
		never := make(chan int)
		xs := []int{1, 2, 3}
		total := 0
		scope {
			a := go deeper(xs, never)
			b := go slow(xs, never)
			total = a.wait() + b.wait()
		}
		w.WriteString(fmt.Sprint(total))
		return Ok()
	})
	s.Handle("GET /blocked", own func(r http.Request, w mut http.ResponseWriter) Result[void] {
		never := make(chan int)
		xs := []int{1, 2, 3}
		scope {
			_ = go at(xs, 5)
			time.Sleep(time.Hour)
			_ = <-never
		}
		w.WriteString("not reached")
		return Ok()
	})
	s.Handle("GET /gen", own func(r http.Request, w mut http.ResponseWriter) Result[void] {
		xs := []int{1, 2, 3}
		for v := range numbers(xs) {
			w.WriteString(fmt.Sprint(v))
		}
		return Ok()
	})
	mine := st.clone()
	s.Handle("GET /list", own func(r http.Request, w mut http.ResponseWriter) Result[void] {
		w.WriteString(fmt.Sprint(mine.get().list.get()))
		return Ok()
	})
	mine2 := st.clone()
	s.Handle("GET /list/break", own func(r http.Request, w mut http.ResponseWriter) Result[void] {
		scope {
			mine2.get().list.with(func(l mut []string) {
				l.append("c")
				// These wait for the lock that the panic leaves.
				for i := 0; i < 4; i++ {
					_ = go locker(mine2.clone())
				}
				time.Sleep(20 * time.Millisecond)
				l[99] = "d"
			})
		}
		return Ok()
	})
	mine3 := st.clone()
	s.Handle("GET /table/{how}", own func(r http.Request, w mut http.ResponseWriter) Result[void] {
		t := mine3.get()
		match r.Param("how") {
			"read" => w.WriteString(fmt.Sprint(t.table.Read(func(v []int) int { return len(v) })))
			"write" => t.table.Write(func(v mut []int) { v.append(1) })
			"badread" => { _ = t.table.Read(func(v []int) int { return v[99] }) }
			"badwrite" => t.table.Write(func(v mut []int) { v[99] = 1 })
			_ => {}
		}
		return Ok()
	})
	mine4 := st.clone()
	s.Handle("GET /permit/{how}", own func(r http.Request, w mut http.ResponseWriter) Result[void] {
		bad := r.Param("how") == "bad"
		_ = mine4.get().one.With(func() {
			if bad {
				panic("with a permit")
			}
			w.WriteString("had it")
		})
		return Ok()
	})
	count := []string{}
	s.Handle("GET /count/{how}", own func(r http.Request, w mut http.ResponseWriter) Result[void] {
		count.append(r.Path.clone())
		if r.Param("how") == "bad" {
			panic("counting")
		}
		w.WriteString(fmt.Sprint(len(count)))
		return Ok()
	})
	l := net.Listen("tcp", "127.0.0.1:0")?
	fmt.Println(l.Addr())
	buf := make([]byte, 1)
	stop := make(chan bool, 1)
	scope {
		t := go s.ServeUntil(l, stop)
		for os.Stdin.Read(buf)? > 0 {
		}
		stop <- true
		t.wait()?
	}
	fmt.Println("stopped")
	return Ok()
}
`

// With ContainPanics, a panic in a handler, or in what it started, answers 500 and
// the server goes on. What it held locked is unusable afterwards.
func TestHandlerPanics(t *testing.T) {
	bin := buildAlloy(t, panicServer)
	for _, threads := range []string{"1", "4"} {
		t.Run("threads="+threads, func(t *testing.T) { handlerPanics(t, bin, threads) })
	}
}

func handlerPanics(t *testing.T, bin, threads string) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin)
	cmd.Env = append(cmd.Environ(), "ALLOY_THREADS="+threads, "ASAN_OPTIONS=detect_leaks=0")
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	cmd.Stderr = &log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Kill()
	out := bufio.NewReader(pipe)
	addr, err := out.ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	base := "http://" + strings.TrimSpace(addr)
	client := &http.Client{Timeout: 30 * time.Second}
	defer client.CloseIdleConnections()
	get := func(path string, status int, body string) {
		t.Helper()
		r, err := client.Get(base + path)
		if err != nil {
			t.Errorf("%s: %v", path, err)
			return
		}
		defer r.Body.Close()
		b, err := io.ReadAll(r.Body)
		if err != nil || r.StatusCode != status || strings.TrimSpace(string(b)) != body {
			t.Errorf("%s: %d %q %v, want %d %q", path, r.StatusCode, b, err, status, body)
		}
		if r.Header.Get("X-Lost") != "" {
			t.Errorf("%s: a header of the failed handler was sent", path)
		}
	}
	const failed = "Internal Server Error"
	for range 3 {
		get("/ok", 200, "fine")
		get("/index", 500, failed)
		get("/task", 500, failed)
		get("/blocked", 500, failed)
		get("/gen", 500, failed)
		get("/permit/bad", 500, failed)
		get("/permit/good", 200, "had it")
		get("/table/badread", 500, failed)
	}
	// Part of the answer had gone: the client must notice.
	for _, path := range []string{"/late", "/zipped"} {
		if r, err := client.Get(base + path); err == nil {
			b, err := io.ReadAll(r.Body)
			r.Body.Close()
			if err == nil {
				t.Errorf("%s: ended as if complete, with %q", path, b)
			}
		}
	}
	get("/table/write", 200, "")
	get("/table/read", 200, "3")
	get("/table/badwrite", 500, failed)
	get("/table/read", 500, failed)
	get("/list", 200, "[a b]")
	get("/list/break", 500, failed)
	get("/list", 500, failed)
	get("/count/good", 200, "1")
	get("/count/bad", 500, failed)
	get("/count/good", 500, failed)

	// Many at once, over all workers.
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			for j := range 50 {
				switch (i + j) % 5 {
				case 0:
					get("/task", 500, failed)
				case 1:
					get("/gen", 500, failed)
				case 2:
					get("/permit/bad", 500, failed)
				case 3:
					get("/permit/good", 200, "had it")
				case 4:
					get("/ok", 200, "fine")
				}
			}
		})
	}
	wg.Wait()

	client.CloseIdleConnections()
	in.Close()
	rest, _ := io.ReadAll(out)
	if err := cmd.Wait(); err != nil || string(rest) != "stopped\n" {
		t.Errorf("shutdown: %v %q", err, rest)
	}
	for _, want := range []string{
		"panic: index out of range [6] with length 3",
		"panic: late",
		"panic: with a permit",
		"panic: lock of a mutex that a panic left locked",
	} {
		if !strings.Contains(log.String(), want) {
			t.Errorf("no %q in the log", want)
		}
	}
	// One report for each request, whatever else it took down.
	if n := strings.Count(log.String(), "panic: index out of range [99] with length 3\n"); n < 3 {
		t.Errorf("%d reports from tasks", n)
	}
	if t.Failed() {
		s := log.String()
		t.Log(fmt.Sprintf("%.6000s", s))
	}
}

const busyServer = `package main

import (
	"fmt"
	"http"
	"net"
	"strings"
	"time"
)

func at(xs []int, i int) int {
	return xs[i]
}

func chatter(stop Atomic) {
	for stop.load() == 0 {
		fmt.Println(strings.Repeat(".", 3000))
		time.Sleep(10 * time.Microsecond)
	}
}

func main() Result[void] {
	s := http.NewServer()
	s.ContainPanics = true
	s.Handle("GET /ok", own func(r http.Request, w mut http.ResponseWriter) Result[void] {
		w.WriteString("fine")
		return Ok()
	})
	s.Handle("GET /slow", own func(r http.Request, w mut http.ResponseWriter) Result[void] {
		time.Sleep(200 * time.Millisecond)
		w.WriteString("fine")
		return Ok()
	})
	s.Handle("GET /bad", own func(r http.Request, w mut http.ResponseWriter) Result[void] {
		w.WriteString(fmt.Sprint(at([]int{1}, 1)))
		return Ok()
	})
	s.Handle("GET /late", own func(r http.Request, w mut http.ResponseWriter) Result[void] {
		w.WriteString(strings.Repeat("y", 500000))
		w.Flush()?
		panic("late")
	})
	l := net.Listen("tcp", "127.0.0.1:0")?
	fmt.Println(l.Addr())
	stop := atomic(0)
	scope {
		if len(os.Args()) > 1 {
			for i := 0; i < 8; i++ {
				_ = go chatter(stop)
			}
		}
		s.Serve(l)?
	}
	return Ok()
}
`

// startBusy runs the server; it returns its address and what follows on its
// standard output.
func startBusy(t *testing.T, stderr io.Writer, env string, args ...string) (string, *bufio.Reader) {
	bin := buildAlloy(t, strings.Replace(busyServer, `"net"`, "\"net\"\n\t\"os\"", 1))
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = append(cmd.Environ(), env)
	cmd.Stderr = stderr
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cancel()
		cmd.Wait()
	})
	out := bufio.NewReader(pipe)
	addr, err := out.ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(addr), out
}

func statusOf(addr, path string) string {
	client := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	r, err := client.Get("http://" + addr + path)
	if err != nil {
		return err.Error()
	}
	defer r.Body.Close()
	if _, err := io.ReadAll(r.Body); err != nil {
		return err.Error()
	}
	return fmt.Sprint(r.StatusCode)
}

// Panics flush standard output while other tasks wait to write to it.
func TestPanicWhileOthersPrint(t *testing.T) {
	addr, out := startBusy(t, io.Discard, "ALLOY_BACKTRACE=0", "chatter")
	go func() { // a little slower than the writers
		b := make([]byte, 4096)
		for {
			if _, err := out.Read(b); err != nil {
				return
			}
			time.Sleep(20 * time.Microsecond)
		}
	}()
	for i := range 60 {
		if s := statusOf(addr, "/bad"); s != "500" {
			t.Fatalf("request %d: %s", i, s)
		}
	}
	if s := statusOf(addr, "/ok"); s != "200" {
		t.Fatal(s)
	}
}

// A handler runs on its connection's stack: as many can be in progress as there
// can be connections.
func TestHandlersNeedNoStack(t *testing.T) {
	addr, _ := startBusy(t, io.Discard, "ALLOY_MAX_STACKS=40")
	var wg sync.WaitGroup
	for range 60 {
		wg.Go(func() {
			if s := statusOf(addr, "/slow"); s != "200" {
				t.Error(s)
			}
		})
	}
	wg.Wait()
}

// Nobody reads standard error: panics wait, other requests don't.
func TestPanicReportStuck(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	addr, _ := startBusy(t, w, "ALLOY_THREADS=2")
	w.Close()
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 200 {
				_ = statusOf(addr, "/bad")
			}
		})
	}
	time.Sleep(2 * time.Second)
	for range 5 {
		if s := statusOf(addr, "/ok"); s != "200" {
			t.Error(s)
		}
	}
	go io.Copy(io.Discard, r)
	wg.Wait()
}

// A panic in a handler ends the program unless the server is told otherwise.
func TestHandlerPanicEndsProgram(t *testing.T) {
	bin := buildAlloy(t, `package main

import (
	"fmt"
	"http"
	"net"
)

func main() Result[void] {
	s := http.NewServer()
	s.Handle("GET /bad", own func(r http.Request, w mut http.ResponseWriter) Result[void] {
		panic("bad request")
	})
	l := net.Listen("tcp", "127.0.0.1:0")?
	addr := l.Addr()
	scope {
		_ = go s.Serve(l)
		_ = http.Get("http://" + addr + "/bad")
		fmt.Println("still running")
	}
	return Ok()
}
`)
	stdout, stderr, code := command(".", "", 30*time.Second, bin)
	if code != 2 || stdout != "" || !strings.HasPrefix(stderr, "panic: bad request\n") {
		t.Errorf("status %d\n%s%s", code, stdout, stderr)
	}
}

// What was sent before a chunked response was cut arrives.
func TestCutResponseKeepsData(t *testing.T) {
	addr, _ := startBusy(t, io.Discard, "ALLOY_BACKTRACE=0")
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(20 * time.Second))
	io.WriteString(c, "GET /late HTTP/1.1\r\nHost: x\r\n\r\n")
	time.Sleep(300 * time.Millisecond)
	b, err := io.ReadAll(c)
	if n := bytes.Count(b, []byte("y")); err != nil || n < 500000 || bytes.HasSuffix(b, []byte("0\r\n\r\n")) {
		t.Errorf("%d bytes of the body, %v", n, err)
	}
}

// The end of the connection ends an HTTP/1.0 response, so a cut one must not
// end like that.
func TestCutResponseHTTP10(t *testing.T) {
	addr, _ := startBusy(t, io.Discard, "ALLOY_BACKTRACE=0")
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(20 * time.Second))
	io.WriteString(c, "GET /late HTTP/1.0\r\n\r\n")
	if b, err := io.ReadAll(c); err == nil {
		t.Errorf("a clean end after %q", b)
	}
}
