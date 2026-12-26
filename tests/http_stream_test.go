package tests

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const streamServer = `package main

import (
	"compress/gzip"
	"fmt"
	"http"
	"io"
	"net"
	"os"
	"strconv"
	"time"
)

func count(body mut http.BodyReader, most int) Result[(int, int)] {
	buf := make([]byte, 65536)
	total := 0
	sum := 0
	for total < most {
		n := body.Read(buf[:min(len(buf), most - total)])?
		if n == 0 {
			break
		}
		for i := 0; i < n; i++ {
			sum += int(buf[i])
		}
		total += n
	}
	return Ok((total, sum))
}

func pump(body own http.BodyReader, done chan int) {
	n := 0
	if Some(x) := count(body, 1 << 62).ok() {
		a, _ := x
		n = a
	}
	done <- n
}

func main() Result[void] {
	s := http.NewServer()
	s.ContainPanics = true
	if len(os.Args) == 2 && os.Args[1] == "unlimited" {
		s.ReadHeaderTimeout = 200 * time.Millisecond
		s.ReadTimeout = 0
	} else if len(os.Args) > 1 {
		s.ReadTimeout = 500 * time.Millisecond
		s.WriteTimeout = 500 * time.Millisecond
	}
	kept := make(chan http.BodyReader, 8)
	late := kept.clone()
	other := kept.clone()
	s.HandleStream("POST /count", func(r http.Request, body mut http.BodyReader, w mut http.ResponseWriter) Result[void] {
		if r.Query == "big" {
			body.SetLimit(1 << 40)
		}
		total, sum := count(body, 1 << 62)?
		fmt.Fprintf(w, "%d %d %d", total, sum, len(r.Body))
		return Ok()
	})
	s.HandleStream("POST /some/{n}", func(r http.Request, body mut http.BodyReader, w mut http.ResponseWriter) Result[void] {
		n := strconv.Atoi(r.Param("n"))?
		total, _ := count(body, n)?
		fmt.Fprintf(w, "%d", total)
		return Ok()
	})
	s.HandleStream("POST /limit/{n}", func(r http.Request, body mut http.BodyReader, w mut http.ResponseWriter) Result[void] {
		body.SetLimit(strconv.Atoi(r.Param("n"))?)
		total, _ := count(body, 1 << 62)?
		fmt.Fprintf(w, "%d", total)
		return Ok()
	})
	s.HandleStream("POST /ignore", func(r http.Request, body mut http.BodyReader, w mut http.ResponseWriter) Result[void] {
		buf := make([]byte, 100)
		first := body.Read(buf).is_err()
		again := body.Read(buf).is_err()
		fmt.Fprintf(w, "%t %t", first, again)
		return Ok()
	})
	s.HandleStream("POST /gz", func(r http.Request, body mut http.BodyReader, w mut http.ResponseWriter) Result[void] {
		z := gzip.NewReader(body.Share())?
		data := io.ReadAll(z)?
		fmt.Fprintf(w, "%s", string(data))
		return Ok()
	})
	s.HandleStream("POST /keep", own func(r http.Request, body mut http.BodyReader, w mut http.ResponseWriter) Result[void] {
		kept <- body.Share()
		w.WriteString("kept")
		return Ok()
	})
	s.HandleStream("GET /late", own func(r http.Request, body mut http.BodyReader, w mut http.ResponseWriter) Result[void] {
		if Some(h) := <-late {
			old := h.Share()
			buf := make([]byte, 100)
			match old.Read(buf) {
				Ok(n) => fmt.Fprintf(w, "read %d", n)
				Err(e) => w.WriteString(e.message())
			}
		}
		return Ok()
	})
	s.HandleStream("POST /swap", own func(r http.Request, body mut http.BodyReader, w mut http.ResponseWriter) Result[void] {
		if Some(h) := <-other {
			mine := h.Share()
			swap(body, mine)
		}
		w.WriteString("swapped")
		return Ok()
	})
	s.HandleStream("POST /panic", func(r http.Request, body mut http.BodyReader, w mut http.ResponseWriter) Result[void] {
		if r.Query == "flush" {
			w.WriteString("begun")
			w.Flush()?
		}
		count(body, 10)?
		panic("in the middle")
	})
	// Writes the response while another task reads the request.
	s.HandleStream("POST /duplex", func(r http.Request, body mut http.BodyReader, w mut http.ResponseWriter) Result[void] {
		done := make(chan int, 1)
		scope {
			go pump(body.Share(), done)
			for i := 0; i < 50; i++ {
				w.WriteString("tick\n")
				w.Flush()?
			}
		}
		if Some(n) := <-done {
			fmt.Fprintf(w, "%d", n)
		}
		return Ok()
	})
	s.HandleStream("POST /copy", func(r http.Request, body mut http.BodyReader, w mut http.ResponseWriter) Result[void] {
		io.Copy(w, body)?
		return Ok()
	})
	s.HandleStream("GET /down/{mb}", func(r http.Request, body mut http.BodyReader, w mut http.ResponseWriter) Result[void] {
		mb := strconv.Atoi(r.Param("mb"))?
		piece := make([]byte, 1 << 20)
		for i := 0; i < mb; i++ {
			w.Write(piece)?
		}
		return Ok()
	})
	// The reader of /held is read by /pull, which is blocked in it when the
	// handler of /held returns.
	held := make(chan http.BodyReader, 8)
	pull := held.clone()
	s.HandleStream("POST /held", own func(r http.Request, body mut http.BodyReader, w mut http.ResponseWriter) Result[void] {
		held <- body.Share()
		time.Sleep(300 * time.Millisecond)
		if r.Query == "panic" {
			panic("held")
		}
		if r.Query == "big" {
			for i := 0; i < 20000; i++ {
				w.WriteString("0123456789")
			}
			return Ok()
		}
		w.WriteString("returned")
		return Ok()
	})
	s.HandleStream("GET /pull", own func(r http.Request, body mut http.BodyReader, w mut http.ResponseWriter) Result[void] {
		if Some(h) := <-pull {
			other := h.Share()
			buf := make([]byte, 100)
			match other.Read(buf) {
				Ok(n) => fmt.Fprintf(w, "read %d", n)
				Err(_) => w.WriteString("err")
			}
		}
		return Ok()
	})
	s.HandleStream("POST /flushfirst", func(r http.Request, body mut http.BodyReader, w mut http.ResponseWriter) Result[void] {
		w.WriteString("begin, ")
		w.Flush()?
		buf := make([]byte, 100)
		if body.Read(buf).is_err() {
			w.WriteString("refused")
		}
		return Ok()
	})
	s.HandleStream("POST /early", func(r http.Request, body mut http.BodyReader, w mut http.ResponseWriter) Result[void] {
		w.WriteString("early")
		return w.Flush()
	})
	s.HandleStream("POST /halfway", func(r http.Request, body mut http.BodyReader, w mut http.ResponseWriter) Result[void] {
		w.WriteString("begin")
		w.Flush()?
		return Err(errorf("half"))
	})
	s.Handle("GET /half", func(r http.Request, w mut http.ResponseWriter) Result[void] {
		w.WriteString("begin")
		w.Flush()?
		return Err(errorf("half"))
	})
	s.Handle("/whole", func(r http.Request, w mut http.ResponseWriter) Result[void] {
		fmt.Fprintf(w, "whole %d", len(r.Body))
		return Ok()
	})
	l := net.Listen("tcp", "127.0.0.1:0")?
	_ = os.Stdout.WriteString(l.Addr() + "\n")?
	if len(os.Args) > 3 {
		return s.ServeTLS(l, os.Args[2], os.Args[3])
	}
	return s.Serve(l)
}
`

// startServer runs a built server, which prints its address first.
func startServer(t *testing.T, bin string, args ...string) (string, int) {
	t.Helper()
	cmd := exec.Command(bin, args...)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	log := &lockedBuffer{}
	cmd.Stderr = log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cmd.Process.Kill()
		cmd.Wait()
		if s := log.String(); strings.Contains(s, "Sanitizer") || strings.Contains(s, "DATA RACE") || t.Failed() {
			t.Error(s)
		}
	})
	addr, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal(err, log.String())
	}
	return strings.TrimSpace(addr), cmd.Process.Pid
}

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

type wire struct {
	t *testing.T
	c net.Conn
	r *bufio.Reader
}

func dialWire(t *testing.T, addr string) *wire {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	c.SetDeadline(time.Now().Add(20 * time.Second))
	return &wire{t, c, bufio.NewReader(c)}
}

func (w *wire) send(s string) {
	w.t.Helper()
	if _, err := io.WriteString(w.c, s); err != nil {
		w.t.Fatal(err)
	}
}

// answer reads one response: its status, body and whether it says close.
func (w *wire) answer(method string) (int, string, bool) {
	w.t.Helper()
	res, err := http.ReadResponse(w.r, &http.Request{Method: method})
	if err != nil {
		w.t.Fatal(err)
	}
	body, err := io.ReadAll(res.Body)
	if err != nil {
		w.t.Fatal(err)
	}
	return res.StatusCode, string(body), res.Close
}

func (w *wire) expect(status int, body string) {
	w.t.Helper()
	s, b, _ := w.answer("POST")
	if s != status || b != body {
		w.t.Fatalf("got %d %q, want %d %q", s, b, status, body)
	}
}

func (w *wire) closed() {
	w.t.Helper()
	if b, err := w.r.ReadByte(); err == nil {
		w.t.Fatalf("the connection goes on: %q...", b)
	} else if e, ok := err.(net.Error); ok && e.Timeout() {
		w.t.Fatal("the connection stays open")
	}
}

func post(path, header, body string) string {
	return "POST " + path + " HTTP/1.1\r\nHost: x\r\n" + header + "\r\n" + body
}

func sized(path, body string) string {
	return post(path, fmt.Sprintf("Content-Length: %d\r\n", len(body)), body)
}

func chunked(path string, pieces ...string) string {
	b := &strings.Builder{}
	for _, p := range pieces {
		fmt.Fprintf(b, "%x;x=1\r\n%s\r\n", len(p), p)
	}
	b.WriteString("0\r\nTrailer: yes\r\n\r\n")
	return post(path, "Transfer-Encoding: chunked\r\n", b.String())
}

func sumOf(s string) int {
	n := 0
	for i := 0; i < len(s); i++ {
		n += int(s[i])
	}
	return n
}

func TestHTTPStreamServer(t *testing.T) {
	bin := buildAlloy(t, streamServer)
	addr, _ := startServer(t, bin)
	whole := "GET /whole HTTP/1.1\r\nHost: x\r\n\r\n"
	long := strings.Repeat("abcdefgh", 100000)
	// A request hidden in a body: it must never be answered as one.
	hidden := "GET /whole HTTP/1.1\r\nHost: x\r\nContent-Length: 9\r\n\r\nsmuggled!"

	t.Run("plain, chunked and pipelined", func(t *testing.T) {
		w := dialWire(t, addr)
		w.send(sized("/count", "hello") + chunked("/count", "he", "llo", long) + sized("/count", "") + whole + sized("/count?big", long) + whole)
		w.expect(200, fmt.Sprintf("5 %d 0", sumOf("hello")))
		w.expect(200, fmt.Sprintf("%d %d 0", 5+len(long), sumOf("hello"+long)))
		w.expect(200, "0 0 0")
		w.expect(200, "whole 0")
		w.expect(200, fmt.Sprintf("%d %d 0", len(long), sumOf(long)))
		w.expect(200, "whole 0")
	})
	t.Run("copy", func(t *testing.T) {
		res, err := http.Post("http://"+addr+"/copy", "text/plain", strings.NewReader(long))
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		got, err := io.ReadAll(res.Body)
		if err != nil || string(got) != long {
			t.Fatal(err, len(got))
		}
	})
	t.Run("early return keeps a short rest", func(t *testing.T) {
		for _, request := range []string{sized("/some/3", hidden), chunked("/some/3", hidden[:10], hidden[10:]), sized("/some/0", hidden), chunked("/some/0", hidden)} {
			w := dialWire(t, addr)
			w.send(request + whole)
			s, _, closes := w.answer("POST")
			if s != 200 || closes {
				t.Fatal(s, closes, request[:20])
			}
			w.expect(200, "whole 0")
		}
	})
	t.Run("early return drops a long rest", func(t *testing.T) {
		big := strings.Repeat(hidden, 8000) // over 256 KB
		for _, request := range []string{sized("/some/3", big), chunked("/some/3", big), chunked("/some/0", big[:100000], big[:200000])} {
			w := dialWire(t, addr)
			go io.WriteString(w.c, request+whole)
			// The client is told: it must not send another request.
			s, _, closes := w.answer("POST")
			if s != 200 || !closes {
				t.Fatal(s, closes)
			}
			if b, err := w.r.ReadByte(); err == nil {
				t.Fatalf("answered again: %q", b)
			}
		}
	})
	t.Run("cut off and malformed", func(t *testing.T) {
		for _, request := range []string{
			post("/count", "Content-Length: 10\r\n", "abc"),
			post("/count", "Transfer-Encoding: chunked\r\n", ""),
			post("/count", "Transfer-Encoding: chunked\r\n", "5\r\nab"),
			post("/count", "Transfer-Encoding: chunked\r\n", "5\r\nabcde"),
			post("/count", "Transfer-Encoding: chunked\r\n", "5\r\nabcde\r\n"),
			post("/count", "Transfer-Encoding: chunked\r\n", "5\r\nabcde\r\n0\r\n"),
			post("/count", "Transfer-Encoding: chunked\r\n", "zz\r\n\r\n"+whole),
			post("/count", "Transfer-Encoding: chunked\r\n", "2\r\nabX\r\n0\r\n\r\n"+whole),
			post("/count", "Transfer-Encoding: chunked\r\n", "2\nab\r\n0\r\n\r\n"+whole),
		} {
			w := dialWire(t, addr)
			w.send(request)
			w.c.(*net.TCPConn).CloseWrite()
			s, _, closes := w.answer("POST")
			if s != 400 || !closes {
				t.Fatalf("%d %v for %q", s, closes, request)
			}
			w.closed()
		}
		// An Err from Read stays one, and the connection ends.
		w := dialWire(t, addr)
		w.send(post("/ignore", "Transfer-Encoding: chunked\r\n", "zz\r\n\r\n"+whole))
		w.expect(200, "true true")
		w.closed()
	})
	t.Run("limit", func(t *testing.T) {
		for _, request := range []string{
			post("/count", "Content-Length: 20000000\r\n", ""),
			post("/count", "Content-Length: 20000000\r\nExpect: 100-continue\r\n", ""),
			sized("/limit/10", "abcdefghijk"),
			chunked("/limit/10", "abcdef", "ghijk"),
			post("/count", "Transfer-Encoding: chunked\r\n", "ffffffffffffffffff\r\n"),
		} {
			w := dialWire(t, addr)
			w.send(request)
			s, _, closes := w.answer("POST")
			if s != 413 && !(s == 400 && strings.Contains(request, "ffff")) || !closes {
				t.Fatalf("%d %v for %q", s, closes, request)
			}
			w.closed()
		}
		w := dialWire(t, addr)
		w.send(sized("/limit/10", "abcdefghij") + chunked("/limit/10", "abcde", "fghij") + whole)
		w.expect(200, "10")
		w.expect(200, "10")
		w.expect(200, "whole 0")
	})
	t.Run("expect", func(t *testing.T) {
		w := dialWire(t, addr)
		w.send(post("/count", "Content-Length: 5\r\nExpect: 100-continue\r\n", ""))
		w.expect(100, "")
		w.send("hello")
		w.expect(200, fmt.Sprintf("5 %d 0", sumOf("hello")))
		// Refused: no 100, and the connection can't be trusted after.
		w.send(post("/some/0", "Content-Length: 5\r\nExpect: 100-continue\r\n", ""))
		s, _, closes := w.answer("POST")
		if s != 200 || !closes {
			t.Fatal(s, closes)
		}
		w.closed()
	})
	t.Run("gzip", func(t *testing.T) {
		packed := &bytes.Buffer{}
		z := gzip.NewWriter(packed)
		io.WriteString(z, "squeezed ")
		z.Close()
		z = gzip.NewWriter(packed)
		io.WriteString(z, "twice")
		z.Close()
		w := dialWire(t, addr)
		w.send(sized("/gz", packed.String()) + chunked("/gz", packed.String()[:7], packed.String()[7:]) + whole)
		w.expect(200, "squeezed twice")
		w.expect(200, "squeezed twice")
		w.expect(200, "whole 0")
	})
	t.Run("a kept reader is dead", func(t *testing.T) {
		w := dialWire(t, addr)
		w.send(sized("/keep", "secret"))
		w.expect(200, "kept")
		// Also once its connection is gone.
		w.c.Close()
		w = dialWire(t, addr)
		w.send("GET /late HTTP/1.1\r\nHost: x\r\n\r\n")
		w.expect(200, "http: request body read after the handler returned")
		w.send(sized("/keep", "secret"))
		w.expect(200, "kept")
		w.send(sized("/swap", strings.Repeat("x", 100)) + whole)
		w.expect(200, "swapped")
		w.expect(200, "whole 0")
	})
	t.Run("panic", func(t *testing.T) {
		w := dialWire(t, addr)
		w.send(sized("/panic", hidden) + whole)
		s, _, closes := w.answer("POST")
		if s != 500 || !closes {
			t.Fatal(s, closes)
		}
		w.closed()
		w = dialWire(t, addr)
		w.send(sized("/panic?flush", hidden) + whole)
		res, err := http.ReadResponse(w.r, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := io.ReadAll(res.Body); err == nil {
			t.Fatalf("a cut response reads as whole: %q", got)
		}
		w = dialWire(t, addr)
		w.send(whole)
		w.expect(200, "whole 0")
	})
	t.Run("read and write at once", func(t *testing.T) {
		for _, expect := range []string{"", "Expect: 100-continue\r\n"} {
			for i := 0; i < 20; i++ {
				w := dialWire(t, addr)
				w.send(post("/duplex", "Content-Length: 100000\r\n"+expect, ""))
				go func() {
					time.Sleep(time.Duration(i%4) * time.Millisecond)
					io.WriteString(w.c, long[:100000])
				}()
				res, err := http.ReadResponse(w.r, nil)
				for err == nil && res.StatusCode == 100 {
					res, err = http.ReadResponse(w.r, nil)
				}
				if err != nil {
					t.Fatal(err)
				}
				got, err := io.ReadAll(res.Body)
				// A client that waits to be asked isn't, if the response got
				// there first: the Read fails at once.
				refused := expect != "" && string(got) == strings.Repeat("tick\n", 50)+"0"
				if err != nil || !refused && string(got) != strings.Repeat("tick\n", 50)+"100000" {
					t.Fatalf("%v %q", err, got)
				}
			}
		}
	})
	t.Run("HEAD and HTTP/1.0", func(t *testing.T) {
		w := dialWire(t, addr)
		w.send("HEAD /down/1 HTTP/1.1\r\nHost: x\r\n\r\n" + whole)
		if s, b, _ := w.answer("HEAD"); s != 200 || b != "" {
			t.Fatal(s, len(b))
		}
		w.expect(200, "whole 0")
		w.send("POST /count HTTP/1.0\r\nContent-Length: 2\r\n\r\nhi")
		w.expect(200, fmt.Sprintf("2 %d 0", sumOf("hi")))
		w.closed()
	})
}

// The answer doesn't wait for what the handler left, nor the connection for a
// Read that another request's handler is in.
func TestHTTPStreamAnswerFirst(t *testing.T) {
	bin := buildAlloy(t, streamServer)
	// With the default time limits, and with none for reads.
	for _, args := range [][]string{nil, {"unlimited"}} {
		addr, _ := startServer(t, bin, args...)
		mode := strings.Join(args, " ")
		soon := func(w *wire, started time.Time) {
			t.Helper()
			if d := time.Since(started); d > time.Second {
				t.Error(mode, "answered after", d)
			}
			w.c.SetDeadline(time.Now().Add(10 * time.Second))
		}
		for _, request := range []string{
			post("/some/0", "Content-Length: 50\r\n", "hello"),
			post("/some/5", "Transfer-Encoding: chunked\r\n", "5\r\nhello\r\n"),
		} {
			w := dialWire(t, addr)
			started := time.Now()
			w.send(request)
			if s, _, closes := w.answer("POST"); s != 200 || !closes {
				t.Fatal(s, closes)
			}
			soon(w, started)
			w.closed()
		}
		// The client waits to be asked, and the response has begun.
		w := dialWire(t, addr)
		started := time.Now()
		w.send(post("/flushfirst", "Content-Length: 5\r\nExpect: 100-continue\r\n", ""))
		if s, b, _ := w.answer("POST"); s != 200 || b != "begin, refused" {
			t.Fatal(s, b)
		}
		soon(w, started)
		// Another request's handler is in a Read of this body.
		for _, path := range []string{"/held", "/held?panic"} {
			held := dialWire(t, addr)
			held.send(post(path, "Content-Length: 50\r\n", ""))
			time.Sleep(100 * time.Millisecond)
			other := dialWire(t, addr)
			other.send("GET /pull HTTP/1.1\r\nHost: x\r\n\r\n")
			started := time.Now()
			s, _, closes := held.answer("POST")
			if (s != 200 && s != 500) || !closes {
				t.Fatal(path, s, closes)
			}
			soon(held, started)
			held.closed()
			if s, b, _ := other.answer("GET"); s != 200 || b != "err" {
				t.Fatal(path, s, b)
			}
		}
		w = dialWire(t, addr)
		w.send(sized("/early", strings.Repeat("x", 1<<20)))
		if s, b, closes := w.answer("POST"); s != 200 || b != "early" || !closes {
			t.Fatal(s, b, closes)
		}
		// Sending on after the handler has returned, while its reader was
		// held, must not reset the connection and lose the answer.
		held := dialWire(t, addr)
		held.send(post("/held?big", "Content-Length: 50\r\n", ""))
		time.Sleep(100 * time.Millisecond)
		other := dialWire(t, addr)
		other.send("GET /pull HTTP/1.1\r\nHost: x\r\n\r\n")
		time.Sleep(350 * time.Millisecond)
		held.send("more")
		time.Sleep(100 * time.Millisecond)
		if s, b, _ := held.answer("POST"); s != 200 || len(b) != 200000 {
			t.Fatal(s, len(b))
		}
		other.answer("GET")
		// Nor may the next request, sent before the answer said "close".
		for range 10 {
			w := dialWire(t, addr)
			go io.WriteString(w.c, sized("/duplex", strings.Repeat("x", 300000))+"GET /pull HTTP/1.1\r\nHost: x\r\n\r\n")
			time.Sleep(30 * time.Millisecond)
			// The connection is rightly kept if all of the body was read before
			// the first flush.
			if s, b, _ := w.answer("POST"); s != 200 || !strings.HasSuffix(b, "tick\n300000") {
				t.Fatal(s, len(b))
			}
		}
		// A response that fails must not read as whole on HTTP/1.0.
		for _, request := range []string{
			"POST /halfway HTTP/1.0\r\nContent-Length: 0\r\n\r\n",
			"GET /half HTTP/1.0\r\n\r\n",
		} {
			w = dialWire(t, addr)
			w.send(request)
			res, err := http.ReadResponse(w.r, nil)
			if err == nil {
				var got []byte
				if got, err = io.ReadAll(res.Body); err == nil {
					t.Errorf("a cut response reads as whole: %q", got)
				}
			}
		}
	}
}

// On a stream route the timeouts are for each read and write.
func TestHTTPStreamSlow(t *testing.T) {
	bin := buildAlloy(t, streamServer)
	addr, _ := startServer(t, bin, "slow")
	w := dialWire(t, addr)
	w.send(post("/count", "Content-Length: 8\r\n", ""))
	for i := 0; i < 8; i++ {
		time.Sleep(150 * time.Millisecond)
		w.send("a")
	}
	w.expect(200, fmt.Sprintf("8 %d 0", 8*'a'))
	// A peer that stalls.
	w.send(post("/count", "Content-Length: 8\r\n", "abc"))
	s, _, closes := w.answer("POST")
	if s != 408 || !closes {
		t.Fatal(s, closes)
	}
	w.closed()
	w = dialWire(t, addr)
	w.send(post("/some/0", "Content-Length: 8\r\n", "abc"))
	w.expect(200, "0")
	w.closed()
	// ReadTimeout 0 is no limit, whatever the header's was.
	unlimited, _ := startServer(t, bin, "unlimited")
	u := dialWire(t, unlimited)
	u.send(post("/count", "Content-Length: 1\r\n", ""))
	time.Sleep(500 * time.Millisecond)
	u.send("a")
	u.expect(200, fmt.Sprintf("1 %d 0", 'a'))
	// One that doesn't read what it asked for.
	w = dialWire(t, addr)
	w.send("GET /down/200 HTTP/1.1\r\nHost: x\r\n\r\n")
	time.Sleep(2 * time.Second)
	n, _ := io.Copy(io.Discard, w.r)
	if n >= 200<<20 {
		t.Fatal("the stalled download was not cut off")
	}
}

func TestHTTPStreamTLS(t *testing.T) {
	ca := newAuthority(t, "ca", nil)
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	cert, keyFile := ca.issue(t, key, func(c *x509.Certificate) {})
	bin := buildAlloy(t, streamServer)
	addr, _ := startServer(t, bin, "slow", cert, keyFile)
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: ca.pool()}}}
	_, port, _ := net.SplitHostPort(addr)
	url := "https://localhost:" + port
	body := strings.Repeat("abcdefgh", 1<<20)
	for _, send := range []io.Reader{strings.NewReader(body), io.MultiReader(strings.NewReader(body))} {
		res, err := client.Post(url+"/copy", "text/plain", send)
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil || res.StatusCode != 200 || string(got) != body {
			t.Fatal(err, res.StatusCode, len(got))
		}
	}
	for _, path := range []string{"/some/3", "/duplex"} {
		res, err := client.Post(url+path, "text/plain", strings.NewReader(body[:1000]))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.ReadAll(res.Body); err != nil || res.StatusCode != 200 {
			t.Fatal(path, err, res.StatusCode)
		}
		res.Body.Close()
	}
}

const streamClient = `package main

import (
	"crypto/tls"
	"fmt"
	"http"
	"io"
	"os"
	"time"
)

// Source gives left bytes of "a", at most step at a time, then fails if told to.
type Source struct {
	left int
	step int
	fail  bool
	pause time.Duration // before each piece
}

func (s mut Source) Read(buf mut []byte) Result[int] {
	time.Sleep(s.pause)
	n := min(len(buf), s.step, s.left)
	if n == 0 && s.fail {
		return Err(errorf("source broke"))
	}
	for i := 0; i < n; i++ {
		buf[i] = 'a'
	}
	s.left -= n
	return Ok(n)
}

func drain(r mut http.StreamResponse) string {
	buf := make([]byte, 65536)
	total := 0
	start := ""
	for {
		match r.Read(buf) {
			Ok(n) => {
				if n == 0 {
					return fmt.Sprintf("%d %d %q", r.Status, total, start)
				}
				if total == 0 {
					start = string(buf[:min(n, 40)])
				}
				total += n
			}
			Err(e) => {
				again := r.Read(buf).is_err()
				return fmt.Sprintf("%d %d err %t", r.Status, total, again)
			}
		}
	}
}

func report(name string, r own Result[http.StreamResponse]) {
	match move(r) {
		Ok(res) => {
			x := move(res)
			fmt.Println(name, drain(x))
		}
		Err(e) => fmt.Println(name, "error:", e.message())
	}
}

// some reads n bytes and drops the response.
func some(c http.Client, url string, n int) Result[void] {
	res := c.Open(http.NewRequest("GET", url))?
	buf := make([]byte, n)
	got := io.ReadFull(res, buf)?
	fmt.Println("some", got)
	return Ok()
}

func upload(c http.Client, url string, length int, send int, step int, expect bool, fail bool) Result[http.StreamResponse] {
	r := http.NewRequest("POST", url)
	if expect {
		r.SetHeader("Expect", "100-continue")
	}
	src := Source{left: send, step: step, fail: fail, pause: time.Duration(0)}
	return c.Upload(r, src, length)
}

func main() Result[void] {
	base := os.Args[1].clone()
	c := http.NewClient()
	c.Timeout = 2 * time.Second
	if len(os.Args) > 3 {
		roots := tls.NewCertPool()
		roots.AppendCertsFromPEM(os.ReadFile(os.Args[3])?)?
		c.TLS.RootCAs = Some(roots)
	}
	if os.Args[2] == "huge" {
		c.Timeout = 30 * time.Second
		report("up", upload(c, base + "/sink", 1 << 30, 1 << 30, 1 << 20, false, false))
		report("chunks", upload(c, base + "/sink", -1, 1 << 30, 1 << 20, false, false))
		report("down", c.Open(http.NewRequest("GET", base + "/huge")))
		return Ok()
	}
	for _, path := range []string{"/sized", "/sized", "/chunked", "/chunked", "/empty", "/gzip", "/gzip", "/gzipempty", "/nocontent", "/sized"} {
		report(path, c.Open(http.NewRequest("GET", base + path)))
	}
	report("head", c.Open(http.NewRequest("HEAD", base + "/sized")))
	for _, path := range []string{"/cut", "/cutchunked", "/badgzip", "/cutgzip"} {
		report(path, c.Open(http.NewRequest("GET", base + path)))
	}
	report("/sized", c.Open(http.NewRequest("GET", base + "/sized")))
	some(c, base + "/sized", 10)?
	some(c, base + "/chunked", 10)?
	some(c, base + "/gzip", 10)?
	report("/sized", c.Open(http.NewRequest("GET", base + "/sized")))
	report("/stall", c.Open(http.NewRequest("GET", base + "/stall")))
	report("/slow", c.Open(http.NewRequest("GET", base + "/slow")))
	report("redirect", c.Open(http.NewRequest("GET", base + "/redirect")))
	report("upload", upload(c, base + "/echo", 100000, 100000, 3000, false, false))
	report("chunks", upload(c, base + "/echo", -1, 100000, 3000, false, false))
	report("none", upload(c, base + "/echo", 0, 0, 10, false, false))
	report("nochunks", upload(c, base + "/echo", -1, 0, 10, false, false))
	report("part", upload(c, base + "/echo", 10, 100, 100, false, false))
	report("short", upload(c, base + "/echo", 100, 10, 100, false, false))
	report("broken", upload(c, base + "/echo", -1, 100, 100, false, true))
	report("expect", upload(c, base + "/echo", 5, 5, 10, true, false))
	report("late", upload(c, base + "/late", 5, 5, 10, true, false))
	report("refused", upload(c, base + "/refuse", 1 << 30, 1 << 30, 65536, true, false))
	report("307", upload(c, base + "/again", 5, 5, 10, false, false))
	report("303", upload(c, base + "/see", 5, 5, 10, false, false))
	report("/sized", c.Open(http.NewRequest("GET", base + "/sized")))
	c.Timeout = 1500 * time.Millisecond
	slow := Source{left: 8, step: 1, fail: false, pause: 300 * time.Millisecond}
	report("slow303", c.Upload(http.NewRequest("POST", base + "/see"), slow, -1))
	start := time.Now()
	report("drip", c.Open(http.NewRequest("GET", base + "/drip")))
	fmt.Println("soon", time.Since(start) < 1400 * time.Millisecond)
	return Ok()
}
`

const streamClientWant = `/sized 200 100000 "0123456789012345678901234567890123456789"
/sized 200 100000 "0123456789012345678901234567890123456789"
/chunked 200 100000 "01234"
/chunked 200 100000 "01234"
/empty 200 0 ""
/gzip 200 100000 "0123456789012345678901234567890123456789"
/gzip 200 100000 "0123456789012345678901234567890123456789"
/gzipempty 200 0 ""
/nocontent 204 0 ""
/sized 200 100000 "0123456789012345678901234567890123456789"
head 200 0 ""
/cut 200 3 err true
/cutchunked 200 3 err true
/badgzip 200 0 err true
/cutgzip 200 ? err true
/sized 200 100000 "0123456789012345678901234567890123456789"
some 10
some 10
some 10
/sized 200 100000 "0123456789012345678901234567890123456789"
/stall 200 3 err true
/slow 200 8 "a"
redirect 200 100000 "0123456789012345678901234567890123456789"
upload 200 ? "100000 length=100000"
chunks 200 ? "100000 length=-1"
none 200 ? "0 length=0"
nochunks 200 ? "0 length=-1"
part 200 ? "10 length=10"
short error: http: the request body ended 90 bytes early
broken error: source broke
expect 200 ? "5 length=5"
late 200 ? "5 length=5"
refused 403 ? "no"
307 error: http: 307 redirect to "/echo": a streamed body can't be sent again
303 200 ? "0 length=0"
/sized 200 100000 "0123456789012345678901234567890123456789"
slow303 200 ? "0 length=0"
drip 200 100000 "0123456789012345678901234567890123456789"
soon true
`

// streamPeer is what the Alloy client talks to. It notes the connection that
// each request came on.
func streamPeer(t *testing.T, secure bool, ca *authority) (string, *lockedBuffer) {
	digits := strings.Repeat("0123456789", 10000)
	packed := &bytes.Buffer{}
	z := gzip.NewWriter(packed)
	io.WriteString(z, digits)
	z.Close()
	log := &lockedBuffer{}
	var conns atomic.Int32
	var ids sync.Map
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		note := func() {
			id, fresh := ids.Load(r.RemoteAddr)
			if !fresh {
				id = conns.Add(1)
				ids.Store(r.RemoteAddr, id)
			}
			fmt.Fprintf(log, "%s %d\n", r.URL.Path, id)
		}
		// An upload is noted once it is whole: a cut one can arrive late.
		if r.URL.Path != "/echo" {
			note()
		}
		raw := func(s string) {
			c, _, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			io.WriteString(c, s)
			c.Close()
		}
		ok := "HTTP/1.1 200 OK\r\n"
		switch r.URL.Path {
		case "/sized":
			w.Header().Set("Content-Length", "100000")
			io.WriteString(w, digits)
		case "/chunked":
			io.WriteString(w, digits[:5])
			w.(http.Flusher).Flush()
			io.WriteString(w, digits[5:])
		case "/empty":
		case "/gzip":
			w.Header().Set("Content-Encoding", "gzip")
			b := packed.Bytes()
			w.Write(b[:5])
			w.(http.Flusher).Flush()
			w.Write(b[5:])
		case "/gzipempty":
			w.Header().Set("Content-Encoding", "gzip")
			w.(http.Flusher).Flush()
		case "/nocontent":
			w.WriteHeader(204)
		case "/cut":
			raw(ok + "Content-Length: 10\r\n\r\nabc")
		case "/cutchunked":
			raw(ok + "Transfer-Encoding: chunked\r\n\r\n3\r\nabc\r\n")
		case "/badgzip":
			w.Header().Set("Content-Encoding", "gzip")
			io.WriteString(w, "not gzip at all")
		case "/cutgzip":
			w.Header().Set("Content-Encoding", "gzip")
			w.Write(packed.Bytes()[:packed.Len()-4])
		case "/stall":
			io.WriteString(w, "abc")
			w.(http.Flusher).Flush()
			select {
			case <-r.Context().Done():
			case <-time.After(10 * time.Second):
			}
		case "/slow":
			for range 8 {
				io.WriteString(w, "a")
				w.(http.Flusher).Flush()
				time.Sleep(400 * time.Millisecond)
			}
		case "/redirect":
			http.Redirect(w, r, "/sized", 302)
		case "/echo", "/late":
			if r.URL.Path == "/late" {
				// Longer than the client waits for "100 Continue".
				time.Sleep(1500 * time.Millisecond)
			}
			got, err := io.ReadAll(r.Body)
			if err != nil {
				return
			}
			if r.URL.Path == "/echo" {
				note()
			}
			fmt.Fprintf(w, "%d length=%d", len(got), r.ContentLength)
		case "/refuse":
			w.WriteHeader(403)
			io.WriteString(w, "no")
		case "/again":
			io.Copy(io.Discard, r.Body)
			http.Redirect(w, r, "/echo", 307)
		case "/drip":
			// A redirect whose body takes a long time.
			w.Header().Set("Location", "/sized")
			w.Header().Set("Content-Length", "100")
			w.WriteHeader(302)
			for range 100 {
				w.(http.Flusher).Flush()
				select {
				case <-r.Context().Done():
					return
				case <-time.After(200 * time.Millisecond):
					io.WriteString(w, "x")
				}
			}
		case "/see":
			io.Copy(io.Discard, r.Body)
			http.Redirect(w, r, "/echo", 303)
		case "/sink":
			n, err := io.Copy(io.Discard, r.Body)
			fmt.Fprintf(w, "%d %v", n, err)
		case "/huge":
			piece := make([]byte, 1<<20)
			for range 1024 {
				w.Write(piece)
			}
		}
	})
	srv := httptest.NewUnstartedServer(mux)
	if secure {
		key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		srv.TLS = &tls.Config{Certificates: []tls.Certificate{ca.pair(t, key, func(c *x509.Certificate) {})}}
		srv.StartTLS()
	} else {
		srv.Start()
	}
	t.Cleanup(srv.Close)
	return srv.URL, log
}

// lengths blanks the sizes that depend on the answer's text.
func lengths(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		f := strings.SplitN(l, " ", 4)
		if len(f) == 4 {
			if n, err := strconv.Atoi(f[2]); err == nil && (n < 40 && strings.Contains("upload chunks none nochunks part expect late refused 303 slow303", f[0]) || f[0] == "/cutgzip" && n > 0) {
				f[2] = "?"
				lines[i] = strings.Join(f, " ")
			}
		}
	}
	return strings.Join(lines, "\n")
}

func TestHTTPStreamClient(t *testing.T) {
	bin := buildAlloy(t, streamClient)
	for _, secure := range []bool{false, true} {
		t.Run(fmt.Sprint("tls=", secure), func(t *testing.T) {
			ca := newAuthority(t, "ca", nil)
			url, log := streamPeer(t, secure, ca)
			args := []string{url, "all"}
			if secure {
				args = append(args, ca.file())
			}
			out, err := exec.Command(bin, args...).CombinedOutput()
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			if got := lengths(string(out)); got != streamClientWant {
				t.Errorf("got:\n%s", got)
			}
			// Bodies read to their end leave the connection for the next
			// request; one that was cut or dropped part-read gives it up.
			var ids []string
			for _, l := range strings.Split(log.String(), "\n") {
				if f := strings.Fields(l); len(f) == 2 {
					ids = append(ids, f[1])
				}
			}
			want := "1 1 1 1 1 1 1 1 1 1 1 1 2 3 3 3 3 4 5 6 6 7 7 7 7 7 7 7 7 8 8 8 9 9 9 9 9 9 9 10"
			if got := strings.Join(ids, " "); got != want {
				t.Errorf("connections %s\n%s", got, log.String())
			}
		})
	}
}

// A gigabyte each way, on both ends, in little memory.
func TestHTTPStreamHuge(t *testing.T) {
	if runtime.GOOS != "linux" || testing.Short() || os.Getenv("ALLOY_SANITIZE") != "" {
		t.Skip("measures memory")
	}
	// peak is what GNU time would say: the most memory the process has held.
	peak := func(t *testing.T, pid int) int {
		status, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
		if err != nil {
			t.Fatal(err)
		}
		_, rest, _ := strings.Cut(string(status), "VmHWM:")
		kb, err := strconv.Atoi(strings.Fields(rest)[0])
		if err != nil {
			t.Fatal(err)
		}
		return kb
	}
	const limit = 50 << 10
	t.Run("server", func(t *testing.T) {
		addr, pid := startServer(t, buildAlloy(t, streamServer))
		zeros := func() io.Reader { return io.LimitReader(zeroReader{}, 1<<30) }
		for _, length := range []int64{1 << 30, -1} {
			req, _ := http.NewRequest("POST", "http://"+addr+"/count?big", zeros())
			req.ContentLength = length
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			got, _ := io.ReadAll(res.Body)
			res.Body.Close()
			if string(got) != fmt.Sprintf("%d 0 0", 1<<30) {
				t.Fatal(string(got))
			}
		}
		res, err := http.Get("http://" + addr + "/down/1024")
		if err != nil {
			t.Fatal(err)
		}
		n, err := io.Copy(io.Discard, res.Body)
		res.Body.Close()
		if err != nil || n != 1<<30 {
			t.Fatal(n, err)
		}
		kb := peak(t, pid)
		t.Logf("server peak %d KB", kb)
		if kb > limit {
			t.Errorf("server held %d KB", kb)
		}
	})
	t.Run("client", func(t *testing.T) {
		url, _ := streamPeer(t, false, nil)
		cmd := exec.Command(buildAlloy(t, streamClient), url, "huge")
		out := &lockedBuffer{}
		cmd.Stdout = out
		cmd.Stderr = out
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		done := make(chan error)
		go func() { done <- cmd.Wait() }()
		most := 0
		for {
			select {
			case err := <-done:
				want := fmt.Sprintf("up 200 16 \"%d <nil>\"\nchunks 200 16 \"%d <nil>\"\ndown 200 %d ", 1<<30, 1<<30, 1<<30)
				if err != nil || !strings.HasPrefix(out.String(), want) {
					t.Fatal(err, out.String())
				}
				t.Logf("client peak %d KB", most)
				if most > limit || most == 0 {
					t.Errorf("client held %d KB", most)
				}
				return
			case <-time.After(5 * time.Millisecond):
				if status, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", cmd.Process.Pid)); err == nil {
					if _, rest, found := strings.Cut(string(status), "VmHWM:"); found {
						kb, _ := strconv.Atoi(strings.Fields(rest)[0])
						most = max(most, kb)
					}
				}
			}
		}
	})
}

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}
