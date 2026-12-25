package tests

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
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

// A panic in a handler, or in a task or generator it started, answers 500 and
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
	if r, err := client.Get(base + "/late"); err == nil {
		b, err := io.ReadAll(r.Body)
		r.Body.Close()
		if err == nil {
			t.Errorf("/late: ended as if complete, with %q", b)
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
