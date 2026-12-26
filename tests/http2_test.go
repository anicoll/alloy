package tests

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/tls"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"math/rand"
	"net"
	"net/http"
	"net/http/httptrace"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

const h2Server = `package main

import (
	"crypto/tls"
	"fmt"
	"http"
	"net"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"time"
)

func main() Result[void] {
	s := http.NewServer()
	s.ContainPanics = true
	mode := os.Getenv("MODE").or("")
	if mode == "off" {
		s.HTTP2 = false
	}
	if mode == "compress" {
		s.Compress = true
	}
	if mode == "short" {
		s.ReadHeaderTimeout = 500 * time.Millisecond
		s.ReadTimeout = 500 * time.Millisecond
		s.WriteTimeout = 500 * time.Millisecond
		s.IdleTimeout = 700 * time.Millisecond
	}
	if mode == "stop" {
		s.ShutdownTimeout = 1500 * time.Millisecond
	}
	if mode == "cap" {
		s.MaxBodyBytes = 1000000
	}
	if mode == "max" || mode == "2^62" {
		most := 9223372036854775807
		if mode == "2^62" {
			most = 4611686018427387904
		}
		s.MaxHeaderBytes = most
		s.MaxBodyBytes = most
		forever := time.Duration(most)
		s.ReadHeaderTimeout = forever
		s.ReadTimeout = forever
		s.WriteTimeout = forever
		s.IdleTimeout = forever
		s.ShutdownTimeout = forever
	}
	cancels := shared(atomic(0))
	finished := shared(atomic(0))
	cancelled2 := cancels.clone()
	finished2 := finished.clone()
	s.Handle("GET /hello", func(r http.Request, w mut http.ResponseWriter) Result[void] {
		fmt.Fprintf(w, "%s %s %s %s %s", r.Proto, r.Method, r.Host(), r.Query, r.Header("X-Test"))
		return Ok()
	})
	s.Handle("GET /from", func(r http.Request, w mut http.ResponseWriter) Result[void] {
		w.WriteString(r.RemoteAddr)
		return Ok()
	})
	s.Handle("GET /headers", func(r http.Request, w mut http.ResponseWriter) Result[void] {
		n := strconv.Atoi(r.QueryParam("n").or("0"))?
		for i := 0; i < n; i++ {
			fmt.Fprintf(w, "%s\n", r.Header(fmt.Sprintf("x-h%d", i)))
		}
		fmt.Fprintf(w, "%s\n", r.Header("Cookie"))
		return Ok()
	})
	s.Handle("GET /long", func(r http.Request, w mut http.ResponseWriter) Result[void] {
		w.SetHeader("X-Long", strings.Repeat("v", 40000))
		w.WriteString("ok")
		return Ok()
	})
	s.Handle("GET /status/{n}", func(r http.Request, w mut http.ResponseWriter) Result[void] {
		w.WriteHeader(strconv.Atoi(r.Param("n"))?)
		w.WriteString("body")
		return Ok()
	})
	s.Handle("GET /close", func(r http.Request, w mut http.ResponseWriter) Result[void] {
		w.SetHeader("Connection", "close")
		w.WriteString("bye")
		return Ok()
	})
	s.Handle("GET /err", func(r http.Request, w mut http.ResponseWriter) Result[void] {
		return Err(errorf("no"))
	})
	s.Handle("GET /big/{n}", func(r http.Request, w mut http.ResponseWriter) Result[void] {
		n := strconv.Atoi(r.Param("n"))?
		piece := make([]byte, 10000)
		for i := 0; i < len(piece); i++ {
			piece[i] = byte(i % 251)
		}
		for n > 0 {
			k := min(n, len(piece))
			w.Write(piece[:k])?
			n -= k
		}
		return Ok()
	})
	s.Handle("POST /echo", func(r http.Request, w mut http.ResponseWriter) Result[void] {
		w.Write(r.Body)?
		return Ok()
	})
	s.HandleStream("POST /pipe", func(r http.Request, body mut http.BodyReader, w mut http.ResponseWriter) Result[void] {
		buf := make([]byte, 10000)
		for {
			n := body.Read(buf)?
			if n == 0 {
				return Ok()
			}
			w.Write(buf[:n])?
			w.Flush()?
		}
	})
	s.HandleStream("POST /count", func(r http.Request, body mut http.BodyReader, w mut http.ResponseWriter) Result[void] {
		buf := make([]byte, 65536)
		total := 0
		sum := 0
		for {
			n := body.Read(buf)?
			if n == 0 {
				break
			}
			for i := 0; i < n; i++ {
				sum += int(buf[i])
			}
			total += n
		}
		fmt.Fprintf(w, "%d %d", total, sum)
		return Ok()
	})
	s.HandleStream("POST /stall", func(r http.Request, body mut http.BodyReader, w mut http.ResponseWriter) Result[void] {
		time.Sleep(time.Duration(strconv.Atoi(r.QueryParam("ms").or("100"))?) * time.Millisecond)
		w.WriteString("stalled")
		return Ok()
	})
	kept := make(chan http.BodyReader, 8)
	late := kept.clone()
	s.HandleStream("POST /keep", own func(r http.Request, body mut http.BodyReader, w mut http.ResponseWriter) Result[void] {
		kept <- body.Share()
		w.WriteString("kept")
		return Ok()
	})
	s.HandleStream("POST /late", own func(r http.Request, body mut http.BodyReader, w mut http.ResponseWriter) Result[void] {
		if Some(h) := <-late {
			old := h.Share()
			buf := make([]byte, 10)
			fmt.Fprintf(w, "%t", old.Read(buf).is_err())
		}
		return Ok()
	})
	// Another request reads the body while its own handler returns.
	given := make(chan http.BodyReader, 1)
	taken := given.clone()
	s.HandleStream("POST /give", own func(r http.Request, body mut http.BodyReader, w mut http.ResponseWriter) Result[void] {
		given <- body.Share()
		time.Sleep(200 * time.Millisecond)
		w.WriteString("given")
		return Ok()
	})
	s.HandleStream("POST /take", own func(r http.Request, body mut http.BodyReader, w mut http.ResponseWriter) Result[void] {
		if Some(h) := <-taken {
			old := h.Share()
			buf := make([]byte, 10)
			fmt.Fprintf(w, "%t", old.Read(buf).is_err())
		}
		return Ok()
	})
	s.Handle("GET /wait", own func(r http.Request, w mut http.ResponseWriter) Result[void] {
		for i := 0; i < 2000 && !cancelled(); i++ {
			time.Sleep(10 * time.Millisecond)
		}
		if cancelled() {
			_ = cancels.get().add(1)
		}
		_ = finished.get().add(1)
		return Ok()
	})
	s.Handle("GET /cancels", own func(r http.Request, w mut http.ResponseWriter) Result[void] {
		fmt.Fprintf(w, "%d %d", cancelled2.get().load(), finished2.get().load())
		return Ok()
	})
	s.Handle("GET /slow/{ms}", func(r http.Request, w mut http.ResponseWriter) Result[void] {
		time.Sleep(time.Duration(strconv.Atoi(r.Param("ms"))?) * time.Millisecond)
		w.WriteString("slow")
		return Ok()
	})
	s.Handle("GET /lump/{n}/{m}", func(r http.Request, w mut http.ResponseWriter) Result[void] {
		for _, part := range []string{"n", "m"} {
			b := make([]byte, strconv.Atoi(r.Param(part))?)
			for i := 0; i < len(b); i++ {
				b[i] = byte(i % 10000 % 251)
			}
			w.Write(b)?
		}
		return Ok()
	})
	s.Handle("GET /late", func(r http.Request, w mut http.ResponseWriter) Result[void] {
		w.WriteString("early")
		w.Flush()?
		time.Sleep(700 * time.Millisecond)
		w.WriteString(strings.Repeat("x", 200000))
		return Ok()
	})
	s.Handle("GET /panic", func(r http.Request, w mut http.ResponseWriter) Result[void] {
		xs := []int{}
		fmt.Fprintf(w, "%d", xs[len(r.Path)])
		return Ok()
	})
	s.Handle("GET /panic/late", func(r http.Request, w mut http.ResponseWriter) Result[void] {
		w.WriteString("some")
		w.Flush()?
		panic("late")
	})
	s.HandleStream("POST /panic", func(r http.Request, body mut http.BodyReader, w mut http.ResponseWriter) Result[void] {
		buf := make([]byte, 10)
		_ = body.Read(buf)?
		panic("in a stream")
	})
	s.Handle("POST /sleepbody/{ms}", func(r http.Request, w mut http.ResponseWriter) Result[void] {
		time.Sleep(time.Duration(strconv.Atoi(r.Param("ms"))?) * time.Millisecond)
		fmt.Fprintf(w, "%d", len(r.Body))
		return Ok()
	})
	s.Handle("GET /p204", func(r http.Request, w mut http.ResponseWriter) Result[void] {
		w.WriteHeader(204)
		w.Flush()?
		panic("after 204")
	})
	l := net.Listen("tcp", "127.0.0.1:0")?
	_ = os.Stdout.WriteString(l.Addr() + "\n")?
	if mode == "stop" {
		cfg := tls.Config{NextProtos: []string{"h2", "http/1.1"}}
		cfg.Certificates.append(tls.LoadX509KeyPair(os.Args[1], os.Args[2])?)
		stop := signal.Notify(os.SIGTERM)
		s.ServeTLSUntil(tls.NewListener(l, cfg)?, stop)?
		_ = os.Stdout.WriteString("stopped\n")?
		return Ok()
	}
	return s.ServeTLS(l, os.Args[1], os.Args[2])
}
`

type h2Fixture struct {
	bin, cert, key string
	ca             *authority
}

// h2Program is the server once built: every test here runs it.
var h2Program []byte

func h2Build(t *testing.T) h2Fixture {
	t.Helper()
	ca := newAuthority(t, "tests", nil)
	cert, key := ca.issue(t, nil, nil)
	if h2Program == nil {
		var err error
		if h2Program, err = os.ReadFile(buildAlloy(t, strings.Replace(h2Server, "r.Host()", `r.Header("Host")`, 1))); err != nil {
			t.Fatal(err)
		}
	}
	bin := filepath.Join(t.TempDir(), "server")
	if err := os.WriteFile(bin, h2Program, 0o755); err != nil {
		t.Fatal(err)
	}
	return h2Fixture{bin, cert, key, ca}
}

func (f h2Fixture) start(t *testing.T, mode string) (string, int) {
	t.Helper()
	t.Setenv("MODE", mode)
	return startServer(t, f.bin, f.cert, f.key)
}

func (f h2Fixture) client(t *testing.T) *http.Client {
	tr := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: f.ca.pool()}, ForceAttemptHTTP2: true}
	t.Cleanup(tr.CloseIdleConnections)
	return &http.Client{Transport: tr, Timeout: 60 * time.Second}
}

func h2Do(t *testing.T, c *http.Client, method, url string, body io.Reader, header ...string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(method, url, body)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < len(header); i += 2 {
		req.Header.Add(header[i], header[i+1])
	}
	res, err := c.Do(req)
	if err != nil {
		t.Errorf("%s %s: %v", method, url, err)
		return &http.Response{Header: http.Header{}}, ""
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Errorf("%s %s: %v", method, url, err)
	}
	if res.ProtoMajor != 2 {
		t.Errorf("%s %s: %s", method, url, res.Proto)
	}
	return res, string(b)
}

func pattern(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i % 10000 % 251)
	}
	return b
}

// HTTP/2 is on unless Server.HTTP2 is false, and a client that doesn't offer it
// gets HTTP/1.1.
func TestHTTP2Default(t *testing.T) {
	f := h2Build(t)
	for _, c := range []struct {
		mode  string
		offer []string
		want  string
	}{
		{"", []string{"h2", "http/1.1"}, "h2"},
		{"", []string{"http/1.1"}, "http/1.1"},
		{"", nil, ""},
		{"off", []string{"h2", "http/1.1"}, "http/1.1"},
	} {
		addr, _ := f.start(t, c.mode)
		conn, err := tls.Dial("tcp", addr, &tls.Config{RootCAs: f.ca.pool(), NextProtos: c.offer})
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		if got := conn.ConnectionState().NegotiatedProtocol; got != c.want {
			t.Errorf("%q, offered %q: %q, want %q", c.mode, c.offer, got, c.want)
		}
		if c.want == "h2" {
			continue
		}
		io.WriteString(conn, "GET /hello HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n")
		if b, _ := io.ReadAll(conn); !strings.HasPrefix(string(b), "HTTP/1.1 200 ") {
			t.Errorf("%q, offered %q: %.100q", c.mode, c.offer, b)
		}
	}
}

func TestHTTP2(t *testing.T) {
	f := h2Build(t)
	addr, _ := f.start(t, "")
	base := "https://" + addr
	c := f.client(t)

	_, got := h2Do(t, c, "GET", base+"/hello?a=1", nil, "X-Test", "yes")
	if want := "HTTP/2.0 GET " + addr + " a=1 yes"; got != want {
		t.Errorf("hello: %q, want %q", got, want)
	}
	res, got := h2Do(t, c, "HEAD", base+"/hello", nil)
	if res.StatusCode != 200 || got != "" || res.ContentLength <= 0 {
		t.Errorf("HEAD: %d %q %d", res.StatusCode, got, res.ContentLength)
	}
	for path, want := range map[string]int{"/nothing": 404, "/err": 500, "/status/204": 204, "/status/304": 304, "/status/418": 418, "/echo": 405} {
		if res, _ := h2Do(t, c, "GET", base+path, nil); res.StatusCode != want {
			t.Errorf("%s: %d, want %d", path, res.StatusCode, want)
		}
	}
	res, got = h2Do(t, c, "GET", base+"/long", nil)
	if got != "ok" || len(res.Header.Get("X-Long")) != 40000 {
		t.Errorf("long header: %q %d", got, len(res.Header.Get("X-Long")))
	}
	for _, n := range []int{0, 1, 4096, 65535, 65536, 100000, 3000000} {
		data := pattern(n)
		if _, got := h2Do(t, c, "POST", base+"/echo", bytes.NewReader(data)); got != string(data) {
			t.Errorf("echo %d: got %d bytes", n, len(got))
		}
		if _, got := h2Do(t, c, "POST", base+"/pipe", bytes.NewReader(data)); got != string(data) {
			t.Errorf("pipe %d: got %d bytes", n, len(got))
		}
		if _, got := h2Do(t, c, "GET", base+"/big/"+strconv.Itoa(n), nil); got != string(data) {
			t.Errorf("big %d: got %d bytes", n, len(got))
		}
		// Without a Content-Length.
		if _, got := h2Do(t, c, "POST", base+"/echo", io.MultiReader(bytes.NewReader(data))); got != string(data) {
			t.Errorf("echo, unsized %d: got %d bytes", n, len(got))
		}
	}
	res, _ = h2Do(t, c, "POST", base+"/echo", bytes.NewReader(make([]byte, 11<<20)))
	if res.StatusCode != 413 {
		t.Errorf("too large: %d", res.StatusCode)
	}
	res, _ = h2Do(t, c, "POST", base+"/echo", io.MultiReader(bytes.NewReader(make([]byte, 11<<20))))
	if res.StatusCode != 413 {
		t.Errorf("too large, unsized: %d", res.StatusCode)
	}

	// Streaming both ways at once.
	r, w := io.Pipe()
	req, _ := http.NewRequest("POST", base+"/pipe", r)
	// The response starts once the first data is back.
	go io.WriteString(w, "message 0;")
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 50; i++ {
		msg := fmt.Sprintf("message %d;", i)
		if i > 0 {
			io.WriteString(w, msg)
		}
		b := make([]byte, len(msg))
		if _, err := io.ReadFull(res.Body, b); err != nil || string(b) != msg {
			t.Fatalf("turn %d: %q %v", i, b, err)
		}
	}
	w.Close()
	if b, err := io.ReadAll(res.Body); err != nil || len(b) != 0 {
		t.Errorf("end of the pipe: %q %v", b, err)
	}
	res.Body.Close()

	// 100 Continue.
	tr := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: f.ca.pool()}, ForceAttemptHTTP2: true, ExpectContinueTimeout: 20 * time.Second}
	defer tr.CloseIdleConnections()
	ec := &http.Client{Transport: tr}
	for _, path := range []string{"/echo", "/pipe"} {
		start := time.Now()
		if _, got := h2Do(t, ec, "POST", base+path, strings.NewReader("expected"), "Expect", "100-continue"); got != "expected" || time.Since(start) > 10*time.Second {
			t.Errorf("expect %s: %q after %v", path, got, time.Since(start))
		}
	}

	// Readers that outlive their handler.
	h2Do(t, c, "POST", base+"/keep", strings.NewReader("abc"))
	if _, got := h2Do(t, c, "POST", base+"/late", nil); got != "true" {
		t.Errorf("late read: %q", got)
	}
	r, w = io.Pipe()
	req, _ = http.NewRequest("POST", base+"/give", r)
	given := make(chan struct{})
	go func() {
		defer close(given)
		if res, err := c.Do(req); err != nil {
			t.Error(err)
		} else {
			io.ReadAll(res.Body)
			res.Body.Close()
		}
	}()
	start := time.Now()
	if _, got := h2Do(t, c, "POST", base+"/take", nil); got != "true" || time.Since(start) > 10*time.Second {
		t.Errorf("a read as its handler returns: %q after %v", got, time.Since(start))
	}
	<-given
	w.Close()

	// Connection: close sends a GOAWAY, and the next request a new connection.
	_, first := h2Do(t, c, "GET", base+"/from", nil)
	h2Do(t, c, "GET", base+"/close", nil)
	time.Sleep(100 * time.Millisecond)
	if _, second := h2Do(t, c, "GET", base+"/from", nil); second == first {
		t.Errorf("Connection: close left the connection: %s", first)
	}

	// HTTP/1.1 is still spoken to those who want it.
	old := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: f.ca.pool()}}}
	defer old.CloseIdleConnections()
	res, err = old.Get(base + "/hello")
	if err != nil || res.ProtoMajor != 1 {
		t.Fatalf("HTTP/1.1: %v", err)
	}
	res.Body.Close()
}

// Many requests at once share a connection, and a slow one holds up nobody.
func TestHTTP2Concurrent(t *testing.T) {
	f := h2Build(t)
	addr, _ := f.start(t, "")
	base := "https://" + addr
	c := f.client(t)
	_, from := h2Do(t, c, "GET", base+"/from", nil)

	start := time.Now()
	var wg sync.WaitGroup
	for i := 0; i < 90; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			reused := false
			trace := &httptrace.ClientTrace{GotConn: func(i httptrace.GotConnInfo) { reused = i.Reused }}
			req, _ := http.NewRequestWithContext(httptrace.WithClientTrace(context.Background(), trace), "GET", base+"/slow/300", nil)
			res, err := c.Do(req)
			if err != nil {
				t.Error(err)
				return
			}
			io.Copy(io.Discard, res.Body)
			res.Body.Close()
			if !reused {
				t.Error("a new connection")
			}
		}()
	}
	wg.Wait()
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("90 requests took %v", d)
	}

	// A response that nobody reads and a body that nobody reads.
	res, err := c.Get(base + "/big/20000000")
	if err != nil {
		t.Fatal(err)
	}
	stalled := make(chan string, 1)
	go func() {
		_, got := h2Do(t, c, "POST", base+"/stall?ms=1000", bytes.NewReader(make([]byte, 8<<20)))
		stalled <- got
	}()
	time.Sleep(200 * time.Millisecond)
	for i := 0; i < 20; i++ {
		data := pattern(200000)
		if _, got := h2Do(t, c, "POST", base+"/echo", bytes.NewReader(data)); got != string(data) {
			t.Errorf("echo beside stalled streams: %d bytes", len(got))
		}
		if _, got := h2Do(t, c, "POST", base+"/count", bytes.NewReader(data)); !strings.HasPrefix(got, "200000 ") {
			t.Errorf("count beside stalled streams: %q", got)
		}
	}
	if got := <-stalled; got != "stalled" {
		t.Errorf("stalled: %q", got)
	}
	n, err := io.Copy(io.Discard, res.Body)
	if n != 20000000 || err != nil {
		t.Errorf("the slow download: %d %v", n, err)
	}
	res.Body.Close()
	if _, again := h2Do(t, c, "GET", base+"/from", nil); again != from {
		t.Errorf("the connection changed: %s, %s", from, again)
	}

	// Large bodies of Handle routes, more than are held at once.
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			data := pattern(4 << 20)
			if _, got := h2Do(t, c, "POST", base+"/echo", bytes.NewReader(data)); got != string(data) {
				t.Errorf("large echo: %d bytes", len(got))
			}
		}()
	}
	wg.Wait()

	// Cancelled requests cancel their handlers.
	for i := 0; i < 20; i++ {
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		req, _ := http.NewRequestWithContext(ctx, "GET", base+"/wait", nil)
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer cancel()
			if res, err := c.Do(req); err == nil {
				res.Body.Close()
				t.Error("not cancelled")
			}
		}()
	}
	wg.Wait()
	want := "20 20"
	got := ""
	for i := 0; i < 100 && got != want; i++ {
		time.Sleep(50 * time.Millisecond)
		_, got = h2Do(t, c, "GET", base+"/cancels", nil)
	}
	if got != want {
		t.Errorf("cancelled handlers: %s, want %s", got, want)
	}

	// A connection that is lost cancels them too.
	raw := dialH2(t, f, addr)
	raw.get(1, "/wait")
	raw.get(3, "/wait")
	time.Sleep(100 * time.Millisecond)
	raw.c.Close()
	want = "22 22"
	for i := 0; i < 100 && got != want; i++ {
		time.Sleep(50 * time.Millisecond)
		_, got = h2Do(t, c, "GET", base+"/cancels", nil)
	}
	if got != want {
		t.Errorf("after a lost connection: %s, want %s", got, want)
	}
}

// Headers as Go's encoder writes them, with its table and Huffman code.
func TestHTTP2Headers(t *testing.T) {
	f := h2Build(t)
	addr, _ := f.start(t, "")
	c := f.client(t)
	r := rand.New(rand.NewSource(1))
	alphabet := "abcdefghijklmnopqrstuvwxyzABCDEFGHIJ0123456789 !\"#$%&'()*+,-./:;<=>?@[\\]^_`{|}~\t\x80\xc3\xff"
	common := []string{}
	value := func() string {
		if len(common) > 0 && r.Intn(2) == 0 {
			return common[r.Intn(len(common))]
		}
		b := make([]byte, r.Intn(1+r.Intn(1+r.Intn(3000))))
		set := alphabet[:1+r.Intn(len(alphabet))]
		for i := range b {
			b[i] = set[r.Intn(len(set))]
		}
		v := strings.Trim(string(b), " \t")
		common = append(common, v)
		return v
	}
	for round := 0; round < 150; round++ {
		n := 1 + r.Intn(12)
		header := []string{}
		want := ""
		for i := 0; i < n; i++ {
			v := value()
			header = append(header, "x-h"+strconv.Itoa(i), v)
			want += v + "\n"
		}
		header = append(header, "Cookie", "a=1; b=2", "Cookie", "c=3")
		want += "a=1; b=2; c=3\n"
		if _, got := h2Do(t, c, "GET", "https://"+addr+"/headers?n="+strconv.Itoa(n), nil, header...); got != want {
			t.Fatalf("round %d: %q\nwant %q", round, got, want)
		}
	}
}

// ---- frames by hand ----

type h2Wire struct {
	t    *testing.T
	c    net.Conn
	r    *bufio.Reader
	addr string
}

type h2Frame struct {
	kind, flags byte
	id          uint32
	data        []byte
}

const (
	h2Data = iota
	h2Headers
	h2Priority
	h2Reset
	h2Settings
	h2Push
	h2Ping
	h2GoAway
	h2Window
	h2Continuation
)

func dialH2Raw(t *testing.T, f h2Fixture, addr string) *h2Wire {
	t.Helper()
	c, err := tls.Dial("tcp", addr, &tls.Config{RootCAs: f.ca.pool(), NextProtos: []string{"h2"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	c.SetDeadline(time.Now().Add(60 * time.Second))
	return &h2Wire{t, c, bufio.NewReader(c), addr}
}

// dialH2 has sent the preface and its settings.
func dialH2(t *testing.T, f h2Fixture, addr string, settings ...uint32) *h2Wire {
	t.Helper()
	w := dialH2Raw(t, f, addr)
	p := []byte{}
	for i := 0; i < len(settings); i += 2 {
		p = binary.BigEndian.AppendUint16(p, uint16(settings[i]))
		p = binary.BigEndian.AppendUint32(p, settings[i+1])
	}
	w.c.Write([]byte("PRI * HTTP/2.0\r\n\r\nSM\r\n\r\n"))
	w.send(h2Settings, 0, 0, p)
	return w
}

func h2Bytes(kind, flags byte, id uint32, data []byte) []byte {
	b := []byte{byte(len(data) >> 16), byte(len(data) >> 8), byte(len(data)), kind, flags}
	return append(binary.BigEndian.AppendUint32(b, id), data...)
}

// send ignores errors: the server may have hung up, which the reads show.
func (w *h2Wire) send(kind, flags byte, id uint32, data []byte) {
	w.c.Write(h2Bytes(kind, flags, id, data))
}

// lit writes headers as literals without indexing.
func lit(pairs ...string) []byte {
	b := []byte{}
	str := func(s string) {
		if len(s) < 127 {
			b = append(b, byte(len(s)))
		} else {
			b = append(b, 127)
			n := len(s) - 127
			for ; n >= 128; n >>= 7 {
				b = append(b, byte(n)|128)
			}
			b = append(b, byte(n))
		}
		b = append(b, s...)
	}
	for i := 0; i < len(pairs); i += 2 {
		b = append(b, 0)
		str(pairs[i])
		str(pairs[i+1])
	}
	return b
}

func (w *h2Wire) head(method, path string, extra ...string) []byte {
	return lit(append([]string{":method", method, ":scheme", "https", ":path", path, ":authority", w.addr}, extra...)...)
}

func (w *h2Wire) get(id uint32, path string) {
	w.send(h2Headers, 5, id, w.head("GET", path))
}

func (w *h2Wire) read() (h2Frame, error) {
	var h [9]byte
	if _, err := io.ReadFull(w.r, h[:]); err != nil {
		return h2Frame{}, err
	}
	f := h2Frame{h[3], h[4], binary.BigEndian.Uint32(h[5:]), make([]byte, int(h[0])<<16|int(h[1])<<8|int(h[2]))}
	_, err := io.ReadFull(w.r, f.data)
	return f, err
}

// status reads the :status that the server's encoder starts a block with.
func h2Status(block []byte) int {
	if len(block) > 0 && block[0] >= 0x88 && block[0] <= 0x8e {
		return []int{200, 204, 206, 304, 400, 404, 500}[block[0]-0x88]
	}
	if len(block) >= 5 && block[0] == 8 {
		n, _ := strconv.Atoi(string(block[2:5]))
		return n
	}
	return 0
}

// outcome reads until the connection fails or stream id is over, and says how.
func (w *h2Wire) outcome(id uint32) string {
	w.t.Helper()
	status, body := 0, 0
	for {
		f, err := w.read()
		if err != nil {
			return "closed: " + err.Error()
		}
		switch {
		case f.kind == h2GoAway:
			return fmt.Sprintf("goaway %d", binary.BigEndian.Uint32(f.data[4:]))
		case f.kind == h2Reset && f.id == id:
			if status != 0 {
				return fmt.Sprintf("%d %d reset %d", status, body, binary.BigEndian.Uint32(f.data))
			}
			return fmt.Sprintf("reset %d", binary.BigEndian.Uint32(f.data))
		case f.kind == h2Headers && f.id == id:
			status = h2Status(f.data)
		case f.kind == h2Data && f.id == id:
			body += len(f.data)
		}
		if f.id == id && (f.kind == h2Data || f.kind == h2Headers) && f.flags&1 != 0 {
			return fmt.Sprintf("%d %d", status, body)
		}
	}
}

// The examples of RFC 7541, C.2 to C.4: requests, which share a table.
func TestHTTP2HpackExamples(t *testing.T) {
	f := h2Build(t)
	addr, _ := f.start(t, "")
	unhex := func(s string) []byte {
		b, err := hex.DecodeString(strings.ReplaceAll(s, " ", ""))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	// Each set has the requests of one connection. /hello says what was decoded;
	// a path of its own takes the place of the example's "/".
	hello := lit(":path", "/hello")
	for _, set := range []struct {
		blocks []string
		want   []string
	}{
		{ // C.3, without Huffman
			[]string{"8286 8441 0f77 7777 2e65 7861 6d70 6c65 2e63 6f6d", "8286 84be 5808 6e6f 2d63 6163 6865", "8287 85bf 400a 6375 7374 6f6d 2d6b 6579 0c63 7573 746f 6d2d 7661 6c75 65"},
			[]string{"www.example.com", "www.example.com", "www.example.com"},
		},
		{ // C.4, with it
			[]string{"8286 8441 8cf1 e3c2 e5f2 3a6b a0ab 90f4 ff", "8286 84be 5886 a8eb 1064 9cbf", "8287 85bf 4088 25a8 49e9 5ba9 7d7f 8925 a849 e95b b8e8 b4bf"},
			[]string{"www.example.com", "www.example.com", "www.example.com"},
		},
	} {
		w := dialH2(t, f, addr)
		for i, block := range set.blocks {
			b := unhex(block)
			// ":path: /" is 0x84 and "/index.html" 0x85: put ours there.
			b = bytes.Replace(b, []byte{b[2]}, hello, 1)
			id := uint32(2*i + 1)
			w.send(h2Headers, 5, id, b)
			want := fmt.Sprintf("HTTP/2.0 GET %s  ", set.want[i])
			got := ""
			for {
				fr, err := w.read()
				if err != nil || fr.kind == h2GoAway || fr.kind == h2Reset {
					t.Fatalf("request %d: %v %v", i, fr, err)
				}
				if fr.id == id && fr.kind == h2Data {
					got += string(fr.data)
				}
				if fr.id == id && fr.flags&1 != 0 {
					break
				}
			}
			if got != want {
				t.Errorf("request %d: %q, want %q", i, got, want)
			}
		}
	}
	// C.2: each kind of representation.
	for _, block := range []string{"400a 6375 7374 6f6d 2d6b 6579 0d63 7573 746f 6d2d 6865 6164 6572", "040c 2f73 616d 706c 652f 7061 7468", "1008 7061 7373 776f 7264 0673 6563 7265 74", "82"} {
		w := dialH2(t, f, addr)
		b := unhex(block)
		full := w.head("GET", "/hello")
		switch b[0] {
		case 0x04:
			full = append(lit(":method", "GET", ":scheme", "https"), b...)
		case 0x82:
			full = append(b, lit(":scheme", "https", ":path", "/hello")...)
		default:
			full = append(full, b...)
		}
		w.send(h2Headers, 5, 1, full)
		got := w.outcome(1)
		if b[0] == 0x04 {
			if !strings.HasPrefix(got, "404 ") {
				t.Errorf("C.2.2: %s", got)
			}
		} else if !strings.HasPrefix(got, "200 ") {
			t.Errorf("C.2 %x: %s", b[0], got)
		}
	}
}

func TestHTTP2Malformed(t *testing.T) {
	f := h2Build(t)
	addr, _ := f.start(t, "")
	u32 := func(v uint32) []byte { return binary.BigEndian.AppendUint32(nil, v) }
	request := func(extra ...string) func(*h2Wire) {
		return func(w *h2Wire) { w.send(h2Headers, 5, 1, w.head("GET", "/hello", extra...)) }
	}
	block := func(b ...byte) func(*h2Wire) {
		return func(w *h2Wire) { w.send(h2Headers, 5, 1, b) }
	}
	fields := func(pairs ...string) func(*h2Wire) {
		return func(w *h2Wire) { w.send(h2Headers, 5, 1, lit(pairs...)) }
	}
	frame := func(kind, flags byte, id uint32, data []byte) func(*h2Wire) {
		return func(w *h2Wire) { w.send(kind, flags, id, data) }
	}
	body := func(length string, parts ...string) func(*h2Wire) {
		return func(w *h2Wire) {
			w.send(h2Headers, 4, 1, w.head("POST", "/echo", "content-length", length))
			for i, p := range parts {
				flags := byte(0)
				if i == len(parts)-1 {
					flags = 1
				}
				w.send(h2Data, flags, 1, []byte(p))
			}
		}
	}
	const reset, refuse = "reset 1", "goaway 1"
	cases := []struct {
		name string
		send func(*h2Wire)
		want string
	}{
		{"a good request", request(), "200 "},
		{"a capital in a name", request("X-Test", "a"), reset},
		{"a colon in a name", request("x:test", "a"), reset},
		{"a space in a name", request("x test", "a"), reset},
		{"an empty name", request("", "a"), reset},
		{"CR in a value", request("x-test", "a\rb"), reset},
		{"LF in a value", request("x-test", "a\nb: c"), reset},
		{"NUL in a value", request("x-test", "a\x00b"), reset},
		{"a space before a value", request("x-test", " a"), reset},
		{"connection", request("connection", "close"), reset},
		{"transfer-encoding", request("transfer-encoding", "chunked"), reset},
		{"keep-alive", request("keep-alive", "1"), reset},
		{"upgrade", request("upgrade", "x"), reset},
		{"te: gzip", request("te", "gzip"), reset},
		{"te: trailers", request("te", "trailers"), "200 "},
		{"expect", request("expect", "magic"), "417 0"},
		{"another host", request("host", "elsewhere"), reset},
		{"two lengths", request("content-length", "0", "content-length", "1"), reset},
		{"a length that isn't a number", request("content-length", "+0"), reset},
		{"a length without a body", request("content-length", "3"), reset},
		{"a pseudo-header twice", request(":method", "GET"), reset},
		{"an unknown pseudo-header", request(":status", "200"), reset},
		{"a pseudo-header after a field", fields(":method", "GET", ":scheme", "https", "a", "b", ":path", "/hello"), reset},
		{"no method", fields(":scheme", "https", ":path", "/hello"), reset},
		{"no scheme", fields(":method", "GET", ":path", "/hello"), reset},
		{"no path", fields(":method", "GET", ":scheme", "https"), reset},
		{"an empty path", fields(":method", "GET", ":scheme", "https", ":path", ""), reset},
		{"a relative path", fields(":method", "GET", ":scheme", "https", ":path", "hello"), reset},
		{"a space in a path", fields(":method", "GET", ":scheme", "https", ":path", "/a b"), reset},
		{"a space in a method", fields(":method", "G T", ":scheme", "https", ":path", "/"), reset},
		{"a port in the authority", fields(":method", "GET", ":scheme", "https", ":path", "/hello", ":authority", "a:80"), "200 "},
		{"a user name in the authority", fields(":method", "GET", ":scheme", "https", ":path", "/hello", ":authority", "u@a"), reset},
		{"an authority without a host", fields(":method", "GET", ":scheme", "https", ":path", "/hello", ":authority", ":80"), reset},
		{"a bad byte in the authority", fields(":method", "GET", ":scheme", "https", ":path", "/hello", ":authority", "a|b"), reset},
		{"a bad host", fields(":method", "GET", ":scheme", "https", ":path", "/hello", "host", "a/b"), reset},
		{"CONNECT", fields(":method", "CONNECT", ":authority", "a:1"), "400 0"},
		{"a body shorter than its length", body("5", "abc"), reset},
		{"a body longer than its length", body("2", "abc"), reset},
		{"a body of its length", body("6", "abc", "def"), "200 6"},
		{"trailers", func(w *h2Wire) {
			w.send(h2Headers, 4, 1, w.head("POST", "/echo"))
			w.send(h2Data, 0, 1, []byte("abc"))
			w.send(h2Headers, 5, 1, lit("x-sum", "1"))
		}, "200 3"},
		{"a pseudo-header in trailers", func(w *h2Wire) {
			w.send(h2Headers, 4, 1, w.head("POST", "/echo"))
			w.send(h2Headers, 5, 1, lit(":path", "/"))
		}, reset},
		{"trailers that don't end", func(w *h2Wire) {
			w.send(h2Headers, 4, 1, w.head("POST", "/echo"))
			w.send(h2Headers, 4, 1, lit("a", "b"))
		}, reset},
		{"padding and priority", func(w *h2Wire) {
			b := append([]byte{3, 0, 0, 0, 0, 16}, w.head("POST", "/echo")...)
			w.send(h2Headers, 4|8|32, 1, append(b, 0, 0, 0))
			w.send(h2Data, 9, 1, []byte{2, 'h', 'i', 0, 0})
		}, "200 2"},
		{"a block in pieces", func(w *h2Wire) {
			for i, b := 0, w.head("GET", "/hello"); i < len(b); i++ {
				kind, flags := byte(h2Continuation), byte(0)
				if i == 0 {
					kind, flags = h2Headers, 1
				}
				if i == len(b)-1 {
					flags |= 4
				}
				w.send(kind, flags, 1, b[i:i+1])
			}
		}, "200 "},
		{"unknown frames and priority", func(w *h2Wire) {
			w.send(77, 0, 0, []byte("x"))
			w.send(h2Priority, 0, 9, []byte{0, 0, 0, 0, 1})
			request()(w)
		}, "200 "},
		{"a table size update", block(append([]byte{0x20, 0x3f, 0xe1, 0x1f}, lit(":method", "GET", ":scheme", "https", ":path", "/hello")...)...), "200 "},

		{"index 0", block(0x80), "goaway 9"},
		{"an index past the table", block(0xff, 0x40), "goaway 9"},
		{"a huge integer", block(0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x01), "goaway 9"},
		{"a cut string", block(0x00, 0x05, 'a'), "goaway 9"},
		{"a table too large", block(0x3f, 0xe2, 0x1f), "goaway 9"},
		{"a table size after a field", block(0x82, 0x20), "goaway 9"},
		{"Huffman padding of zeros", block(0x00, 0x81, 0x00, 0x00), "goaway 9"},
		{"Huffman padding too long", block(0x00, 0x82, 0x1f, 0xff, 0x00), "goaway 9"},
		{"the Huffman end mark", block(0x00, 0x84, 0xff, 0xff, 0xff, 0xff, 0x00), "goaway 9"},

		{"a large frame", frame(h2Ping, 0, 0, make([]byte, 16385)), "goaway 6"},
		{"DATA on stream 0", frame(h2Data, 0, 0, []byte("a")), refuse},
		{"DATA on an idle stream", frame(h2Data, 0, 3, []byte("a")), refuse},
		{"DATA with too much padding", frame(h2Data, 8, 1, []byte{5, 1}), refuse},
		{"HEADERS on stream 0", frame(h2Headers, 5, 0, lit("a", "b")), refuse},
		{"HEADERS on an even stream", frame(h2Headers, 5, 2, lit("a", "b")), refuse},
		{"an old stream again", func(w *h2Wire) {
			w.get(5, "/hello")
			w.outcome(5)
			w.get(3, "/hello")
		}, "goaway 5"},
		{"a stream that depends on itself", func(w *h2Wire) {
			w.send(h2Headers, 5|32, 1, append([]byte{0, 0, 0, 1, 1}, w.head("GET", "/hello")...))
		}, reset},
		{"DATA after the end", func(w *h2Wire) {
			w.get(1, "/slow/500")
			w.send(h2Data, 0, 1, []byte("a"))
		}, "reset 5"},
		{"CONTINUATION alone", frame(h2Continuation, 4, 1, nil), refuse},
		{"a frame inside a block", func(w *h2Wire) {
			w.send(h2Headers, 1, 1, w.head("GET", "/hello"))
			w.send(h2Ping, 0, 0, make([]byte, 8))
		}, refuse},
		{"RST_STREAM on stream 0", frame(h2Reset, 0, 0, u32(8)), refuse},
		{"RST_STREAM on an idle stream", frame(h2Reset, 0, 1, u32(8)), refuse},
		{"RST_STREAM of 3 bytes", frame(h2Reset, 0, 1, []byte{0, 0, 0}), refuse},
		{"SETTINGS on a stream", frame(h2Settings, 0, 1, nil), refuse},
		{"SETTINGS of 5 bytes", frame(h2Settings, 0, 0, make([]byte, 5)), "goaway 6"},
		{"a SETTINGS answer with a body", frame(h2Settings, 1, 0, make([]byte, 6)), "goaway 6"},
		{"ENABLE_PUSH 2", frame(h2Settings, 0, 0, []byte{0, 2, 0, 0, 0, 2}), refuse},
		{"a huge window setting", frame(h2Settings, 0, 0, []byte{0, 4, 0x80, 0, 0, 0}), "goaway 3"},
		{"a small frame setting", frame(h2Settings, 0, 0, []byte{0, 5, 0, 0, 0, 100}), refuse},
		{"PING on a stream", frame(h2Ping, 0, 1, make([]byte, 8)), refuse},
		{"PING of 7 bytes", frame(h2Ping, 0, 0, make([]byte, 7)), "goaway 6"},
		{"PUSH_PROMISE", frame(h2Push, 4, 1, u32(2)), refuse},
		{"WINDOW_UPDATE of 0", frame(h2Window, 0, 0, u32(0)), refuse},
		{"a window past the limit", frame(h2Window, 0, 0, u32(0x7fffffff)), "goaway 3"},
		{"a stream window of 0", func(w *h2Wire) {
			w.get(1, "/slow/500")
			w.send(h2Window, 0, 1, u32(0))
		}, reset},
		{"a stream window past the limit", func(w *h2Wire) {
			w.get(1, "/slow/500")
			w.send(h2Window, 0, 1, u32(0x7fffffff))
		}, "reset 3"},
		{"more than the stream's window", func(w *h2Wire) {
			w.send(h2Headers, 4, 1, w.head("POST", "/stall?ms=500"))
			for i := 0; i < 5; i++ {
				w.send(h2Data, 0, 1, make([]byte, 16000))
			}
		}, "reset 3"},

		// Limits.
		{"a header list too large", func(w *h2Wire) {
			// One entry of 4000 bytes in the table, referred to again and again.
			b := append([]byte{0x40, 1, 'a', 0x7f, 0xa1, 0x1e}, bytes.Repeat([]byte{'x'}, 4000)...)
			b = append(b, bytes.Repeat([]byte{0xbe}, 30000)...)
			w.send(h2Headers, 1, 1, b[:16000])
			w.send(h2Continuation, 0, 1, b[16000:32000])
			w.send(h2Continuation, 4, 1, b[32000:])
		}, "431 0"},
		{"a header block too large", func(w *h2Wire) {
			w.send(h2Headers, 1, 1, make([]byte, 16000))
			for i := 0; i < 17; i++ {
				w.send(h2Continuation, 0, 1, make([]byte, 16000))
			}
		}, "goaway 11"},
		{"endless empty CONTINUATION", func(w *h2Wire) {
			w.send(h2Headers, 1, 1, nil)
			for i := 0; i < 2000; i++ {
				w.send(h2Continuation, 0, 1, nil)
			}
		}, "goaway 11"},
	}
	for _, c := range cases {
		w := dialH2(t, f, addr)
		c.send(w)
		got := w.outcome(1)
		if got != c.want && !(strings.HasSuffix(c.want, " ") && strings.HasPrefix(got, c.want)) {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}

	// A wrong preface and a wrong first frame.
	for _, first := range [][]byte{[]byte("GET / HTTP/1.1\r\nHost: a\r\n\r\n"), append([]byte("PRI * HTTP/2.0\r\n\r\nSM\r\n\r\n"), h2Bytes(h2Ping, 0, 0, make([]byte, 8))...)} {
		w := dialH2Raw(t, f, addr)
		w.c.Write(first)
		if got := w.outcome(1); got != "goaway 1" {
			t.Errorf("%q: %s", first[:8], got)
		}
	}
}

func TestHTTP2Floods(t *testing.T) {
	f := h2Build(t)
	addr, _ := f.start(t, "")
	u32 := func(v uint32) []byte { return binary.BigEndian.AppendUint32(nil, v) }
	floods := map[string]func(*h2Wire) []byte{
		"PING":     func(*h2Wire) []byte { return h2Bytes(h2Ping, 0, 0, make([]byte, 8)) },
		"SETTINGS": func(*h2Wire) []byte { return h2Bytes(h2Settings, 0, 0, nil) },
		"WINDOW_UPDATE": func(*h2Wire) []byte {
			return h2Bytes(h2Window, 0, 0, u32(1))
		},
		"PRIORITY": func(*h2Wire) []byte { return h2Bytes(h2Priority, 0, 3, []byte{0, 0, 0, 0, 1}) },
		"unknown":  func(*h2Wire) []byte { return h2Bytes(99, 0, 0, nil) },
	}
	id := uint32(1)
	floods["rapid reset"] = func(w *h2Wire) []byte {
		b := append(h2Bytes(h2Headers, 5, id, w.head("GET", "/wait")), h2Bytes(h2Reset, 0, id, u32(8))...)
		id += 2
		return b
	}
	floods["streams past the limit"] = func(w *h2Wire) []byte {
		b := h2Bytes(h2Headers, 5, id, w.head("GET", "/wait"))
		id += 2
		return b
	}
	floods["empty DATA"] = func(*h2Wire) []byte { return h2Bytes(h2Data, 0, 1, nil) }
	for name, flood := range floods {
		id = 1
		w := dialH2(t, f, addr)
		if name == "empty DATA" {
			w.send(h2Headers, 4, 1, w.head("POST", "/count"))
		}
		sent := make(chan struct{})
		go func() {
			defer close(sent)
			for i := 0; i < 20000; i++ {
				if _, err := w.c.Write(flood(w)); err != nil {
					return
				}
			}
		}()
		got := ""
		for got == "" {
			fr, err := w.read()
			if err != nil {
				got = "closed: " + err.Error()
			} else if fr.kind == h2GoAway {
				got = fmt.Sprintf("goaway %d", binary.BigEndian.Uint32(fr.data[4:]))
			}
		}
		if got != "goaway 11" {
			t.Errorf("%s: %s", name, got)
		}
		w.c.Close()
		<-sent
	}
	// Past the limit of streams, a stream is refused.
	w := dialH2(t, f, addr)
	for i := uint32(0); i <= 100; i++ {
		w.get(2*i+1, "/slow/500")
	}
	if got := w.outcome(201); got != "reset 7" {
		t.Errorf("stream 101: %s", got)
	}
	if got := w.outcome(199); got != "200 4" {
		t.Errorf("stream 100: %s", got)
	}
	// The server is none the worse.
	c := f.client(t)
	h2Do(t, c, "GET", "https://"+addr+"/hello", nil)
}

// A client that sends requests and reads no answers is not read from: what it
// is owed stays small.
func TestHTTP2Unread(t *testing.T) {
	f := h2Build(t)
	addr, pid := f.start(t, "")
	w := dialH2(t, f, addr)
	w.c.SetWriteDeadline(time.Now().Add(5 * time.Second))
	id := uint32(1)
	b := []byte{}
	for i := 0; i < 200000; i++ {
		b = append(b, h2Bytes(h2Headers, 5, id, w.head("HEAD", "/long"))...)
		id += 2
		if len(b) > 1<<16 {
			if _, err := w.c.Write(b); err != nil {
				break
			}
			b = b[:0]
		}
	}
	if peak := peakKB(pid); os.Getenv("ALLOY_SANITIZE") == "" && peak > 100000 {
		t.Errorf("%d KB for a client that reads nothing", peak)
	}
	h2Do(t, f.client(t), "GET", "https://"+addr+"/hello", nil)
}

func peakKB(pid int) int {
	b, _ := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/status")
	for _, line := range strings.Split(string(b), "\n") {
		if rest, ok := strings.CutPrefix(line, "VmHWM:"); ok {
			n, _ := strconv.Atoi(strings.Fields(rest)[0])
			return n
		}
	}
	return 0
}

// Windows of the client's choosing hold up only what they are for.
func TestHTTP2Windows(t *testing.T) {
	f := h2Build(t)
	addr, _ := f.start(t, "")
	u32 := func(v uint32) []byte { return binary.BigEndian.AppendUint32(nil, v) }
	w := dialH2(t, f, addr, 4, 0) // no room on a new stream
	w.get(1, "/big/100000")
	w.get(3, "/status/204")
	if got := w.outcome(3); got != "204 0" {
		t.Fatalf("beside a stream without a window: %s", got)
	}
	// One byte, then the rest.
	w.send(h2Window, 0, 1, u32(1))
	for {
		fr, err := w.read()
		if err != nil {
			t.Fatal(err)
		}
		if fr.kind == h2Data && fr.id == 1 {
			if len(fr.data) != 1 {
				t.Fatalf("%d bytes in a window of 1", len(fr.data))
			}
			break
		}
	}
	// A larger setting opens the streams that are there.
	w.send(h2Settings, 0, 0, []byte{0, 4, 0, 1, 0, 0})
	w.send(h2Window, 0, 0, u32(1<<20))
	w.send(h2Window, 0, 1, u32(1<<20))
	if got := w.outcome(1); got != "0 99999" {
		t.Errorf("the rest: %s", got)
	}
}

// One large Write is sent from the handler's own buffer, which must be let go
// of whatever becomes of the stream.
func TestHTTP2LargeWrites(t *testing.T) {
	f := h2Build(t)
	addr, _ := f.start(t, "short")
	c := f.client(t)
	var wg sync.WaitGroup
	for _, n := range [][2]int{{65536, 0}, {65537, 1}, {131072, 131073}, {3000000, 10}, {10, 3000000}, {200000, 200000}} {
		wg.Go(func() {
			want := string(pattern(n[0])) + string(pattern(n[1]))
			if _, got := h2Do(t, c, "GET", fmt.Sprintf("https://%s/lump/%d/%d", addr, n[0], n[1]), nil); got != want {
				t.Errorf("%d: %d bytes, or others", n, len(got))
			}
		})
	}
	wg.Wait()
	w := dialH2(t, f, addr)
	for id := uint32(1); id < 40; id += 2 {
		w.get(id, "/lump/3000000/3000000")
	}
	time.Sleep(50 * time.Millisecond)
	for id := uint32(1); id < 20; id += 2 {
		w.send(h2Reset, 0, id, []byte{0, 0, 0, 8})
	}
	// The others run out of time, as the client gives no window.
	if got := w.outcome(39); !strings.HasSuffix(got, " reset 8") {
		t.Errorf("without a window: %s", got)
	}
	w.get(41, "/hello")
	if got := w.outcome(41); !strings.HasPrefix(got, "200 ") {
		t.Errorf("after that: %s", got)
	}
}

func TestHTTP2Timeouts(t *testing.T) {
	f := h2Build(t)
	addr, _ := f.start(t, "short")
	u32 := func(v uint32) []byte { return binary.BigEndian.AppendUint32(nil, v) }
	after := func(what string, w *h2Wire, id uint32, want string) {
		t.Helper()
		start := time.Now()
		got := w.outcome(id)
		if got != want && !(strings.HasSuffix(want, " ") && strings.HasPrefix(got, want)) || time.Since(start) > 5*time.Second {
			t.Errorf("%s: %s after %v, want %s", what, got, time.Since(start), want)
		}
	}
	// WriteTimeout is for writes: a handler may take longer.
	c := f.client(t)
	for range 5 {
		if _, b := h2Do(t, c, "GET", "https://"+addr+"/slow/700", nil); b != "slow" {
			t.Errorf("a handler that takes longer than WriteTimeout: %q", b)
		}
	}
	if _, b := h2Do(t, c, "GET", "https://"+addr+"/late", nil); len(b) != 200005 {
		t.Errorf("a pause after Flush: %d bytes", len(b))
	}
	after("idle", dialH2(t, f, addr), 1, "goaway 0")
	w := dialH2(t, f, addr)
	w.send(h2Headers, 1, 1, nil)
	after("a header block that stays open", w, 1, "goaway 11")
	w = dialH2(t, f, addr)
	w.send(h2Headers, 4, 1, w.head("POST", "/echo"))
	after("a body that stays away", w, 1, "408 ")
	w = dialH2(t, f, addr)
	w.send(h2Headers, 4, 1, w.head("POST", "/count"))
	after("a streamed body that stays away", w, 1, "408 ")
	w = dialH2(t, f, addr, 4, 0)
	w.get(1, "/big/10")
	after("a response without a window", w, 1, "200 0 reset 8")
	w = dialH2(t, f, addr, 4, 0)
	w.get(1, "/big/1000000")
	after("a large response without a window", w, 1, "200 0 reset 8")
	// A client that stops reading is cut off, and costs no more.
	w = dialH2(t, f, addr, 4, 0x7fffffff)
	w.send(h2Window, 0, 0, u32(1<<30))
	w.get(1, "/big/200000000")
	time.Sleep(2 * time.Second)
	n, _ := io.Copy(io.Discard, w.r)
	if n >= 200000000 {
		t.Errorf("a client that doesn't read got all %d bytes", n)
	}
}

func TestHTTP2Panics(t *testing.T) {
	f := h2Build(t)
	t.Setenv("MODE", "")
	cmd := exec.Command(f.bin, f.cert, f.key)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	log := &lockedBuffer{}
	cmd.Stderr = log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cmd.Process.Kill()
		cmd.Wait()
		if s := log.String(); strings.Contains(s, "DATA RACE") || strings.Contains(s, "AddressSanitizer") && !strings.Contains(s, "LeakSanitizer") || t.Failed() {
			t.Error(s)
		}
	}()
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal(err, log.String())
	}
	base := "https://" + strings.TrimSpace(line)
	c := f.client(t)
	_, from := h2Do(t, c, "GET", base+"/from", nil)
	for i := 0; i < 3; i++ {
		if res, got := h2Do(t, c, "GET", base+"/panic", nil); res.StatusCode != 500 || got != "Internal Server Error\n" {
			t.Errorf("panic: %d %q", res.StatusCode, got)
		}
		if res, _ := h2Do(t, c, "POST", base+"/panic", strings.NewReader("abc")); res.StatusCode != 500 {
			t.Errorf("panic in a stream: %d", res.StatusCode)
		}
		res, err := c.Get(base + "/panic/late")
		if err == nil {
			_, err = io.ReadAll(res.Body)
			res.Body.Close()
		}
		if err == nil {
			t.Error("a response cut by a panic looks whole")
		}
	}
	if _, again := h2Do(t, c, "GET", base+"/from", nil); again != from {
		t.Errorf("a panic ended the connection: %s, %s", from, again)
	}
}

// A shutdown says GOAWAY, and finishes what is running.
func TestHTTP2Shutdown(t *testing.T) {
	f := h2Build(t)
	t.Setenv("MODE", "stop")
	s := startPeer(t, f.bin, f.cert, f.key)
	base := "https://" + s.addr
	c := f.client(t)
	h2Do(t, c, "GET", base+"/hello", nil)
	idle := dialH2(t, f, s.addr)
	busy := dialH2(t, f, s.addr)
	busy.get(1, "/slow/700")
	got := make(chan string, 1)
	go func() {
		_, b := h2Do(t, c, "GET", base+"/slow/700", nil)
		got <- b
	}()
	time.Sleep(200 * time.Millisecond)
	// One that outlasts ShutdownTimeout is cancelled.
	forever := dialH2(t, f, s.addr)
	forever.get(1, "/wait")
	time.Sleep(50 * time.Millisecond)
	start := time.Now()
	s.cmd.Process.Signal(syscall.SIGTERM)
	if o := idle.outcome(1); o != "goaway 0" {
		t.Errorf("idle: %s", o)
	}
	if o := busy.outcome(1); o != "goaway 0" {
		t.Errorf("busy: %s", o)
	}
	busy.get(3, "/hello") // not taken any more
	if o := busy.outcome(1); o != "200 4" {
		t.Errorf("busy, after its GOAWAY: %s", o)
	}
	if o := busy.outcome(3); !strings.HasPrefix(o, "closed: ") {
		t.Errorf("a stream after the GOAWAY: %s", o)
	}
	if b := <-got; b != "slow" {
		t.Errorf("the request in progress: %q", b)
	}
	if o := forever.outcome(1); o != "goaway 0" {
		t.Errorf("forever: %s", o)
	}
	forever.outcome(1)
	busy.c.Close()
	idle.c.Close()
	stdout, stderr := s.stop(t)
	if stdout != "stopped\n" || stderr != "" || time.Since(start) > 8*time.Second {
		t.Errorf("stopped: %q %q after %v", stdout, stderr, time.Since(start))
	}
}

func TestHTTP2Compress(t *testing.T) {
	f := h2Build(t)
	addr, _ := f.start(t, "compress")
	c := f.client(t)
	c.Transport.(*http.Transport).DisableCompression = true
	for _, n := range []string{"2000", "1000000"} {
		res, got := h2Do(t, c, "GET", "https://"+addr+"/big/"+n, nil, "Accept-Encoding", "gzip")
		_ = res
		z, err := gzip.NewReader(strings.NewReader(got))
		// Untyped data written with Write is text/plain.
		if err != nil {
			t.Errorf("%s: %v", n, err)
			continue
		}
		b, err := io.ReadAll(z)
		if want, _ := strconv.Atoi(n); err != nil || len(b) != want {
			t.Errorf("%s: %d bytes, %v", n, len(b), err)
		}
	}
}

func TestHTTP2Curl(t *testing.T) {
	out, err := exec.Command("curl", "--version").Output()
	if err != nil || !strings.Contains(string(out), "HTTP2") {
		t.Skip("no curl with HTTP/2")
	}
	f := h2Build(t)
	addr, _ := f.start(t, "")
	cmd := exec.Command("curl", "-sS", "--http2", "--cacert", f.ca.file(), "--noproxy", "*", "-w", " %{http_version};", "-d", "posted", "https://"+addr+"/echo", "--next", "--cacert", f.ca.file(), "-w", " %{http_version}", "-H", "Expect: 100-continue", "--data-binary", "@-", "https://"+addr+"/count")
	cmd.Stdin = bytes.NewReader(make([]byte, 5<<20))
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	got, err := cmd.CombinedOutput()
	if err != nil || string(got) != "posted 2;5242880 0 2" {
		t.Errorf("curl: %q %v", got, err)
	}
}

// Bodies that Handle routes collect are let go on again as soon as the oldest
// has arrived, not when its handler returns.
func TestHTTP2CollectedBodies(t *testing.T) {
	f := h2Build(t)
	addr, _ := f.start(t, "")
	c := f.client(t)
	h2Do(t, c, "GET", "https://"+addr+"/hello", nil)
	var wg sync.WaitGroup
	start := time.Now()
	for i, ms := range []string{"8000", "0"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			time.Sleep(time.Duration(i) * 10 * time.Millisecond)
			_, got := h2Do(t, c, "POST", "https://"+addr+"/sleepbody/"+ms, bytes.NewReader(make([]byte, 9000000)))
			if got != "9000000" {
				t.Errorf("sleepbody/%s: %q", ms, got)
			}
			if d := time.Since(start); ms == "0" && d > 6*time.Second {
				t.Errorf("the second body waited for the first handler: %v", d)
			}
		}()
	}
	wg.Wait()
}

// cutOff sends what next makes, n times at most, then a PING: the server must
// have said ENHANCE_YOUR_CALM before it answers that.
func (w *h2Wire) cutOff(what string, n int, next func(id uint32) []byte) {
	w.t.Helper()
	sent := make(chan struct{})
	go func() {
		defer close(sent)
		for i := 0; i < n; i++ {
			if _, err := w.c.Write(next(uint32(2*i + 1))); err != nil {
				return
			}
		}
		w.send(h2Ping, 0, 0, make([]byte, 8))
	}()
	for {
		fr, err := w.read()
		got := ""
		switch {
		case err != nil:
			got = "closed: " + err.Error()
		case fr.kind == h2GoAway:
			got = fmt.Sprintf("goaway %d", binary.BigEndian.Uint32(fr.data[4:]))
		case fr.kind == h2Ping:
			got = "still there"
		default:
			continue
		}
		// With the race detector the server can be so slow that its allowance
		// refills faster than the client spends it.
		if got != "goaway 11" && os.Getenv("ALLOY_SANITIZE") != "thread" {
			w.t.Errorf("%s: %s", what, got)
		}
		break
	}
	w.c.Close()
	<-sent
}

// A reset that the client makes the server send costs it as much as one of its
// own (CVE-2025-8671).
func TestHTTP2ProvokedResets(t *testing.T) {
	f := h2Build(t)
	addr, _ := f.start(t, "")
	u32 := func(v uint32) []byte { return binary.BigEndian.AppendUint32(nil, v) }
	var w *h2Wire
	get := func(id uint32) []byte { return h2Bytes(h2Headers, 5, id, w.head("GET", "/slow/20")) }
	post := func(id uint32, path string, extra ...string) []byte {
		return h2Bytes(h2Headers, 4, id, w.head("POST", path, extra...))
	}
	for name, next := range map[string]func(uint32) []byte{
		"DATA after the end": func(id uint32) []byte { return append(get(id), h2Bytes(h2Data, 0, id, []byte("x"))...) },
		"a window of 0":      func(id uint32) []byte { return append(get(id), h2Bytes(h2Window, 0, id, u32(0))...) },
		"a window too large": func(id uint32) []byte { return append(get(id), h2Bytes(h2Window, 0, id, u32(0x7fffffff))...) },
		"a short PRIORITY":   func(id uint32) []byte { return append(get(id), h2Bytes(h2Priority, 0, id, []byte{0})...) },
		"PRIORITY on itself": func(id uint32) []byte {
			return append(get(id), h2Bytes(h2Priority, 0, id, append(u32(id), 0))...)
		},
		"HEADERS on itself": func(id uint32) []byte {
			return h2Bytes(h2Headers, 5|32, id, append(append(u32(id), 0), w.head("GET", "/hello")...))
		},
		"a wrong length": func(id uint32) []byte {
			return append(post(id, "/count", "content-length", "5"), h2Bytes(h2Data, 1, id, []byte("x"))...)
		},
		"bad trailers": func(id uint32) []byte {
			return append(post(id, "/count"), h2Bytes(h2Headers, 4, id, lit("a", "b"))...)
		},
	} {
		w = dialH2(t, f, addr)
		w.cutOff(name, 1500, next)
	}
}

// Header lists over the limit are paid for wherever they come.
func TestHTTP2HeaderBombs(t *testing.T) {
	f := h2Build(t)
	addr, _ := f.start(t, "")
	// A name of 4000 bytes in the table, then fields that each copy it.
	bomb := append([]byte{0x40, 0x7f, 0xa1, 0x1e}, bytes.Repeat([]byte("a"), 4000)...)
	bomb = append(bomb, 0)
	for len(bomb) < 60000 {
		bomb = append(bomb, 0x7e, 0)
	}
	block := func(id uint32) []byte {
		b := h2Bytes(h2Headers, 1, id, bomb[:16000])
		b = append(b, h2Bytes(h2Continuation, 0, id, bomb[16000:32000])...)
		b = append(b, h2Bytes(h2Continuation, 0, id, bomb[32000:48000])...)
		return append(b, h2Bytes(h2Continuation, 4, id, bomb[48000:])...)
	}
	w := dialH2(t, f, addr)
	w.cutOff("in trailers", 300, func(id uint32) []byte {
		return append(h2Bytes(h2Headers, 4, id, w.head("POST", "/count")), block(id)...)
	})
	w = dialH2(t, f, addr)
	w.get(1, "/wait")
	w.send(h2GoAway, 0, 0, make([]byte, 8))
	w.cutOff("after the client's GOAWAY", 300, func(id uint32) []byte { return block(id + 2) })
}

// A client may cancel many requests at once, but not without end.
func TestHTTP2ResetAllowance(t *testing.T) {
	f := h2Build(t)
	addr, _ := f.start(t, "")
	w := dialH2(t, f, addr)
	cancel := func(id uint32) []byte {
		return append(h2Bytes(h2Headers, 5, id, w.head("GET", "/wait")), h2Bytes(h2Reset, 0, id, []byte{0, 0, 0, 8})...)
	}
	// As a browser does that leaves a page, several times over.
	id := uint32(1)
	for range 8 {
		b := []byte{}
		for range 100 {
			b = append(b, cancel(id)...)
			id += 2
		}
		w.c.Write(b)
		time.Sleep(100 * time.Millisecond)
	}
	w.get(id, "/status/204")
	if got := w.outcome(id); got != "204 0" {
		t.Fatalf("after 800 cancelled requests: %s", got)
	}
	first := id + 2
	w.cutOff("cancelling without end", 3000, func(i uint32) []byte { return cancel(first + i - 1) })
}

// A header block over the limit is answered, unless it is far over.
func TestHTTP2LargeHeaderBlock(t *testing.T) {
	f := h2Build(t)
	addr, _ := f.start(t, "")
	w := dialH2(t, f, addr)
	send := func(id uint32, block []byte) {
		for first := true; first || len(block) > 0; first = false {
			k := min(len(block), 16384)
			kind, flags := byte(h2Continuation), byte(0)
			if first {
				kind, flags = h2Headers, 1
			}
			if k == len(block) {
				flags |= 4
			}
			w.send(kind, flags, id, block[:k])
			block = block[k:]
		}
	}
	send(1, w.head("GET", "/hello", "cookie", strings.Repeat("~", 70000)))
	if got := w.outcome(1); got != "431 0" {
		t.Errorf("70 KB: %s", got)
	}
	w.get(3, "/status/204")
	if got := w.outcome(3); got != "204 0" {
		t.Errorf("after a 431: %s", got)
	}
	send(5, make([]byte, 300000))
	if got := w.outcome(5); got != "goaway 11" {
		t.Errorf("300 KB: %s", got)
	}
}

// A 204 that has been flushed has begun: a panic after it sends no second one.
func TestHTTP2FlushedNoContent(t *testing.T) {
	f := h2Build(t)
	addr, _ := f.start(t, "")
	old, err := tls.Dial("tcp", addr, &tls.Config{RootCAs: f.ca.pool()})
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	old.SetDeadline(time.Now().Add(20 * time.Second))
	fmt.Fprintf(old, "GET /p204 HTTP/1.1\r\nHost: x\r\n\r\n")
	got, _ := io.ReadAll(old)
	if !bytes.HasPrefix(got, []byte("HTTP/1.1 204 ")) || bytes.Count(got, []byte("HTTP/1.1")) != 1 {
		t.Errorf("HTTP/1.1: %q", got)
	}
	w := dialH2(t, f, addr)
	w.get(1, "/p204")
	heads := 0
	for {
		fr, err := w.read()
		if err != nil {
			t.Fatal(err)
		}
		if fr.id == 1 && fr.kind == h2Headers {
			heads++
		}
		if fr.id == 1 && (fr.kind == h2Reset || fr.flags&1 != 0) {
			break
		}
	}
	w.send(h2Ping, 0, 0, make([]byte, 8))
	for {
		fr, err := w.read()
		if err != nil || fr.kind == h2Ping {
			break
		}
		if fr.id == 1 && fr.kind == h2Headers {
			heads++
		}
	}
	if heads != 1 {
		t.Errorf("HTTP/2: %d response heads", heads)
	}
}

func TestHTTP2HugeLimits(t *testing.T) {
	f := h2Build(t)
	for _, mode := range []string{"max", "2^62"} {
		addr, _ := f.start(t, mode)
		c := f.client(t)
		h2Do(t, c, "GET", "https://"+addr+"/hello", nil)
		if _, got := h2Do(t, c, "POST", "https://"+addr+"/echo", strings.NewReader("hi")); got != "hi" {
			t.Errorf("%s: echo %q", mode, got)
		}
		// A header block that takes a while, after a while with no streams.
		w := dialH2(t, f, addr)
		time.Sleep(200 * time.Millisecond)
		b := w.head("GET", "/from")
		w.send(h2Headers, 1, 1, b[:5])
		time.Sleep(200 * time.Millisecond)
		w.send(h2Continuation, 4, 1, b[5:])
		if got := w.outcome(1); !strings.HasPrefix(got, "200 ") {
			t.Errorf("%s: %s", mode, got)
		}
	}
}

// The bodies that running requests hold on one connection are limited.
func TestHTTP2HeldBodies(t *testing.T) {
	f := h2Build(t)
	addr, _ := f.start(t, "cap")
	const size = 1_000_000
	// post sends a body of size bytes as the windows allow.
	post := func(w *h2Wire, conn *int, id uint32, path string) {
		t.Helper()
		w.send(h2Headers, 4, id, w.head("POST", path))
		window := 65535
		for left := size; left > 0; {
			k := min(left, window, *conn, 16384)
			if k > 0 {
				left -= k
				window -= k
				*conn -= k
				flags := byte(0)
				if left == 0 {
					flags = 1
				}
				w.send(h2Data, flags, id, make([]byte, k))
				continue
			}
			fr, err := w.read()
			switch {
			case err != nil:
				t.Fatal(err)
			case fr.kind == h2Reset || fr.kind == h2GoAway:
				t.Fatalf("stream %d refused", id)
			case fr.kind == h2Window && fr.id == 0:
				*conn += int(binary.BigEndian.Uint32(fr.data))
			case fr.kind == h2Window && fr.id == id:
				window += int(binary.BigEndian.Uint32(fr.data))
			}
		}
	}

	w, conn := dialH2(t, f, addr), 65535
	for id := uint32(1); id < 23; id += 2 {
		post(w, &conn, id, "/sleepbody/5000")
	}
	time.Sleep(300 * time.Millisecond)
	w.send(h2Headers, 4, 23, w.head("POST", "/sleepbody/0"))
	if got := w.outcome(23); got != "reset 7" {
		t.Errorf("a body past the limit: %s", got)
	}
	w.get(25, "/hello")
	if got := w.outcome(25); !strings.HasPrefix(got, "200 ") {
		t.Errorf("no body, past the limit: %s", got)
	}
	w.outcome(21)
	time.Sleep(300 * time.Millisecond)
	post(w, &conn, 27, "/sleepbody/0")
	if got := w.outcome(27); got != "200 7" {
		t.Errorf("after the handlers: %s", got)
	}

	// A handler that has returned holds no body, though its response waits.
	w, conn = dialH2(t, f, addr, 4, 0), 65535
	for id := uint32(1); id < 23; id += 2 {
		post(w, &conn, id, "/sleepbody/0")
	}
	time.Sleep(300 * time.Millisecond)
	post(w, &conn, 23, "/sleepbody/0")
	w.send(h2Window, 0, 23, binary.BigEndian.AppendUint32(nil, 65535))
	if got := w.outcome(23); got != "200 7" {
		t.Errorf("after handlers whose responses wait: %s", got)
	}
}

// Many uploads at once are no reason to refuse any, however small the
// limit is: the windows of 100 streams alone are 6.5 MB.
func TestHTTP2SmallBodyLimit(t *testing.T) {
	f := h2Build(t)
	addr, _ := f.start(t, "cap")
	c := f.client(t)
	h2Do(t, c, "GET", "https://"+addr+"/hello", nil)
	var wg sync.WaitGroup
	start := time.Now()
	for range 90 {
		wg.Go(func() {
			for range 2 {
				if _, got := h2Do(t, c, "POST", "https://"+addr+"/sleepbody/0", bytes.NewReader(make([]byte, 900000))); got != "900000" {
					t.Errorf("%q", got)
				}
			}
		})
	}
	wg.Wait()
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("180 uploads took %v", d)
	}
}

// Streams that are all open before their bodies arrive can't hold more than
// the cap between them: all but the oldest still arriving are refused.
func TestHTTP2HeldBodiesOpened(t *testing.T) {
	f := h2Build(t)
	addr, pid := f.start(t, "")
	w := dialH2(t, f, addr)
	const n, size = 100, 10_000_000
	var mu sync.Mutex
	conn := 65535
	window, left := map[uint32]int{}, map[uint32]int{}
	refused, answered := map[uint32]bool{}, map[uint32]bool{}
	for i := range n {
		id := uint32(2*i + 1)
		window[id], left[id] = 65535, size
		w.send(h2Headers, 4, id, w.head("POST", "/sleepbody/8000"))
	}
	go func() {
		for {
			fr, err := w.read()
			if err != nil {
				return
			}
			mu.Lock()
			switch {
			case fr.kind == h2Window && fr.id == 0:
				conn += int(binary.BigEndian.Uint32(fr.data))
			case fr.kind == h2Window:
				window[fr.id] += int(binary.BigEndian.Uint32(fr.data))
			case fr.kind == h2Reset && binary.BigEndian.Uint32(fr.data) == 7:
				refused[fr.id] = true
			case fr.kind == h2Data && fr.flags&1 != 0:
				answered[fr.id] = true
			}
			mu.Unlock()
		}
	}()
	chunk := make([]byte, 16384)
	push := func(id uint32) (sent, over bool) {
		mu.Lock()
		k := max(0, min(len(chunk), left[id], window[id], conn))
		if refused[id] {
			k = 0
		}
		left[id] -= k
		window[id] -= k
		conn -= k
		end := left[id] == 0
		over = end || refused[id]
		mu.Unlock()
		if k > 0 {
			flags := byte(0)
			if end {
				flags = 1
			}
			w.send(h2Data, flags, id, chunk[:k])
		}
		return k > 0, over
	}
	for start, pending := time.Now(), true; pending; {
		sent := false
		pending = false
		for i := range n {
			s, over := push(uint32(2*i + 1))
			sent = sent || s
			pending = pending || !over
		}
		if !sent {
			time.Sleep(time.Millisecond)
		}
		if time.Since(start) > 20*time.Second {
			t.Fatal("the uploads stalled")
		}
	}
	count := func(m map[uint32]bool) int {
		mu.Lock()
		defer mu.Unlock()
		return len(m)
	}
	whole := n - count(refused)
	if whole < 1 || whole > 5 {
		t.Errorf("%d bodies were taken whole", whole)
	}
	if peak := peakKB(pid); os.Getenv("ALLOY_SANITIZE") == "" && peak > 150_000 {
		t.Errorf("%d KB held", peak)
	}
	wait := func(want int) {
		for start := time.Now(); count(answered) < want; time.Sleep(10 * time.Millisecond) {
			if time.Since(start) > 20*time.Second {
				t.Fatalf("%d of %d answered", count(answered), want)
			}
		}
	}
	wait(whole)
	mu.Lock()
	window[2*n+1], left[2*n+1] = 65535, 16000
	mu.Unlock()
	w.send(h2Headers, 4, 2*n+1, w.head("POST", "/sleepbody/0"))
	push(2*n + 1)
	wait(whole + 1)
	w.get(2*n+3, "/hello")
	wait(whole + 2)
}
