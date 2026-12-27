package tests

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/tls"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// h2Driver does what its arguments say, one after the other, and prints a line
// for each request.
const h2Driver = `package main

import (
	"crypto/tls"
	"errors"
	"fmt"
	"http"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
)

type source struct {
	at   int
	size int
}

func (s mut source) Read(buf mut []byte) Result[int] {
	n := min(len(buf), s.size - s.at, 30000)
	for i := 0; i < n; i++ {
		buf[i] = byte((s.at + i) % 10000 % 251)
	}
	s.at += n
	return Ok(n)
}

func pattern(n int) []byte {
	b := make([]byte, n)
	for i := 0; i < n; i++ {
		b[i] = byte(i % 10000 % 251)
	}
	return b
}

func sum(from int, b []byte) int {
	n := from
	for i := 0; i < len(b); i++ {
		n = (n * 31 + int(b[i])) % 1000000007
	}
	return n
}

func line(status int, proto string, size int, total int, conn string) string {
	return fmt.Sprintf("%d %s %d %d %s", status, proto, size, total, conn)
}

func read_all(res mut http.StreamResponse) Result[string] {
	buf := make([]byte, 50000)
	size := 0
	total := 0
	for {
		n := res.Read(buf)?
		if n == 0 {
			return Ok(line(res.Status, res.Proto, size, total, res.Header("X-Conn")))
		}
		size += n
		total = sum(total, buf[:n])
	}
}

// op is "verb,number,url".
func op(c http.Client, what string) Result[string] {
	parts := strings.SplitN(what, ",", 3)
	verb := parts[0].clone()
	n := strconv.Atoi(parts[1])?
	url := parts[2].clone()
	if verb == "get" || verb == "head" || verb == "post" {
		method := "GET"
		if verb == "head" {
			method = "HEAD"
		}
		if verb == "post" {
			method = "POST"
		}
		r := http.NewRequest(method, url)
		r.SetHeader("X-Test", "yes")
		if verb == "post" {
			r.Body = pattern(n)
		}
		res := c.Do(r)?
		out := line(res.Status, res.Proto, len(res.Body), sum(0, res.Body), res.Header("X-Conn"))
		if len(res.Header("X-Say")) > 0 {
			out += " " + res.Header("X-Say")
		}
		return Ok(out)
	}
	if verb == "hold" {
		// A response left unread while another request runs.
		res := c.Open(http.NewRequest("GET", url))?
		other := op(c, "get,0," + url + "2")?
		fmt.Println(other)
		return read_all(res)
	}
	if verb == "open" {
		res := c.Open(http.NewRequest("GET", url))?
		return read_all(res)
	}
	if verb == "upload" || verb == "chunked" || verb == "expect" {
		r := http.NewRequest("POST", url)
		if verb == "expect" {
			r.SetHeader("Expect", "100-continue")
		}
		length := n
		if verb == "chunked" {
			length = -1
		}
		body := source{at: 0, size: n}
		res := c.Upload(r, body, length)?
		return read_all(res)
	}
	if verb == "part" {
		// Some of a body, then drop it.
		res := c.Open(http.NewRequest("GET", url))?
		buf := make([]byte, n)
		got := res.Read(buf)?
		return Ok(fmt.Sprintf("%d read %t", res.Status, got > 0))
	}
	if verb == "kind" {
		// What sort of failure a request ends in.
		match op(c, "get,0," + url) {
			Ok(_) => return Ok("none")
			Err(e) => return Ok(fmt.Sprintf("%v %v: %v", errors.Of(e), net.IsTimeout(e), e))
		}
	}
	if verb == "cancel" {
		timed := time.WithTimeout(time.Millisecond * time.Duration(n), func() Result[string] {
			return op(c, "get,0," + url)
		})
		match timed {
			Ok(_) => return Ok("in time")
			Err(_) => return Ok("cancelled")
		}
	}
	if verb == "cancelpost" {
		timed := time.WithTimeout(time.Millisecond * time.Duration(n), func() Result[string] {
			return op(c, "upload,50000000," + url)
		})
		match timed {
			Ok(_) => return Ok("in time")
			Err(_) => return Ok("cancelled")
		}
	}
	return Err(errorf("no such verb: %s", verb))
}

// within is how long a request may take, 0 for any time.
func report(c http.Client, what string, within int) string {
	started := time.Now()
	said := answer(c, what)
	if within > 0 && time.Since(started) > time.Millisecond * time.Duration(within) {
		return "late: " + said
	}
	return said
}

func answer(c http.Client, what string) string {
	match op(c, what) {
		Ok(s) => return s.clone()
		Err(e) => return "error: " + e.message()
	}
}

func main() Result[void] {
	c := http.NewClient()
	c.HTTP2 = true
	pool := tls.NewCertPool()
	pool.AppendCertsFromPEM(os.ReadFile(os.Getenv("CA").or(""))?)?
	c.TLS = tls.Config{RootCAs: Some(pool)}
	args := os.Args()
	within := 0
	for i := 1; i < len(args); i++ {
		a := args[i].clone()
		if strings.HasPrefix(a, "timeout=") {
			c.Timeout = time.Millisecond * time.Duration(strconv.Atoi(a[8:])?)
		} else if strings.HasPrefix(a, "max=") {
			c.MaxBodyBytes = strconv.Atoi(a[4:])?
		} else if strings.HasPrefix(a, "sleep=") {
			time.Sleep(time.Millisecond * time.Duration(strconv.Atoi(a[6:])?))
		} else if a == "huge" {
			c.Timeout = time.Duration(9223372036854775807)
			c.MaxBodyBytes = 9223372036854775807
			c.MaxIdlePerHost = 9223372036854775807
		} else if a == "close" {
			c.CloseIdle()
		} else if strings.HasPrefix(a, "within=") {
			within = strconv.Atoi(a[7:])?
		} else if strings.HasPrefix(a, "par=") || strings.HasPrefix(a, "every=") {
			// The next argument, so many times: at once, or one each 20 ms.
			n := strconv.Atoi(a[strings.IndexByte(a, '=') + 1:])?
			i++
			what := args[i].clone()
			results := make(chan string, n)
			scope {
				for k := 0; k < n; k++ {
					go func() {
						results <- report(c, what, within)
					}()
					if a[0] == 'e' {
						time.Sleep(time.Millisecond * 20)
					}
				}
			}
			for k := 0; k < n; k++ {
				if Some(s) := <-results {
					fmt.Println(s)
				}
			}
		} else {
			fmt.Println(report(c, a, within))
		}
	}
	return Ok()
}
`

var h2DriverBin []byte

type h2Client struct {
	t   *testing.T
	bin string
	ca  *authority
}

// h2DriverBuild builds the driver once: every test here runs it.
func h2DriverBuild(t *testing.T) h2Client {
	t.Helper()
	if h2DriverBin == nil {
		var err error
		if h2DriverBin, err = os.ReadFile(buildAlloy(t, h2Driver)); err != nil {
			t.Fatal(err)
		}
	}
	bin := filepath.Join(t.TempDir(), "client")
	if err := os.WriteFile(bin, h2DriverBin, 0o755); err != nil {
		t.Fatal(err)
	}
	return h2Client{t, bin, newAuthority(t, "tests", nil)}
}

func (c h2Client) run(args ...string) []string {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, c.bin, args...)
	cmd.Env = append(os.Environ(), "CA="+c.ca.file())
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	err := cmd.Run()
	if s := errs.String(); err != nil || strings.Contains(s, "Sanitizer") || strings.Contains(s, "DATA RACE") {
		c.t.Fatalf("%v: %v\n%s%s", args, err, out.String(), s)
	}
	return strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
}

func (c h2Client) certificate() tls.Certificate {
	c.t.Helper()
	cert, key := c.ca.issue(c.t, nil, nil)
	pair, err := tls.LoadX509KeyPair(cert, key)
	if err != nil {
		c.t.Fatal(err)
	}
	return pair
}

func h2Sum(b []byte) int {
	n := 0
	for _, x := range b {
		n = (n*31 + int(x)) % 1000000007
	}
	return n
}

// h2Line is what the driver prints for a body, without the connection.
func h2Line(status int, proto string, body []byte) string {
	return fmt.Sprintf("%d %s %d %d ", status, proto, len(body), h2Sum(body))
}

type h2Go struct {
	url       string
	cancelled atomic.Int32
	conns     atomic.Int32
}

// serve is Go's server, over HTTP/2 or, with old, HTTP/1.1.
func (c h2Client) serve(old bool, streams int) *h2Go {
	c.t.Helper()
	s := &h2Go{}
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Conn", r.RemoteAddr)
		q := r.URL.Query()
		n, _ := strconv.Atoi(q.Get("n"))
		ms, _ := strconv.Atoi(q.Get("ms"))
		select {
		case <-time.After(time.Duration(ms) * time.Millisecond):
		case <-r.Context().Done():
			s.cancelled.Add(1)
			return
		}
		switch r.URL.Path {
		case "/echo":
			if r.Method == "POST" && q.Get("duplex") == "" {
				b, _ := io.ReadAll(r.Body)
				w.Write(b)
				return
			}
			http.NewResponseController(w).EnableFullDuplex()
			io.Copy(w, r.Body)
		case "/big":
			w.Write(pattern(n))
		case "/status":
			w.WriteHeader(n)
		case "/head":
			w.Header().Set("Content-Length", "1234")
		case "/say":
			w.Header().Set("X-Say", r.Method+" "+r.Host+" "+r.Header.Get("X-Test")+" "+r.URL.RawQuery)
		case "/redirect":
			http.Redirect(w, r, "/big?n=7", http.StatusFound)
		case "/gzip":
			w.Header().Set("Content-Encoding", "gzip")
			z := gzip.NewWriter(w)
			z.Write(pattern(n))
			z.Close()
		case "/hints":
			w.Header().Set("Link", "</a>")
			w.WriteHeader(103)
			w.Write([]byte("hinted"))
		case "/trailer":
			w.Header().Set("Trailer", "X-Sum")
			w.Write([]byte("body"))
			w.Header().Set("X-Sum", "1")
		case "/abort":
			w.Write(pattern(100000))
			w.(http.Flusher).Flush()
			panic(http.ErrAbortHandler)
		case "/refuse":
			w.WriteHeader(413)
		}
	})
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		c.t.Fatal(err)
	}
	srv := &http.Server{Handler: h, TLSConfig: &tls.Config{Certificates: []tls.Certificate{c.certificate()}},
		ConnState: func(_ net.Conn, state http.ConnState) {
			if state == http.StateNew {
				s.conns.Add(1)
			}
		}}
	if old {
		srv.TLSNextProto = map[string]func(*http.Server, *tls.Conn, http.Handler){}
	}
	if streams > 0 {
		srv.HTTP2 = &http.HTTP2Config{MaxConcurrentStreams: streams}
	}
	go srv.ServeTLS(l, "", "")
	c.t.Cleanup(func() { srv.Close() })
	s.url = "https://" + l.Addr().String()
	return s
}

// want compares lines by their start.
func (c h2Client) want(got []string, want ...string) {
	c.t.Helper()
	if len(got) != len(want) {
		c.t.Errorf("%d lines, want %d: %q", len(got), len(want), got)
		return
	}
	for i := range got {
		if !strings.HasPrefix(got[i], want[i]) {
			c.t.Errorf("line %d: %q, want %q", i, got[i], want[i])
		}
	}
}

func h2Conns(lines []string) int {
	seen := []string{}
	for _, l := range lines {
		f := strings.Fields(l)
		if len(f) > 4 && strings.HasPrefix(f[1], "HTTP/") && !slices.Contains(seen, f[4]) {
			seen = append(seen, f[4])
		}
	}
	return len(seen)
}

func TestHTTP2Client(t *testing.T) {
	c := h2DriverBuild(t)
	s := c.serve(false, 0)
	u := s.url
	args, want := []string{}, []string{}
	add := func(op, line string) {
		args, want = append(args, op), append(want, line)
	}
	ok := func(body []byte) string { return h2Line(200, "HTTP/2.0", body) }
	for _, n := range []int{0, 1, 65535, 65536, 300000, 3000000} {
		size := strconv.Itoa(n)
		data := pattern(n)
		add("post,"+size+","+u+"/echo", ok(data))
		add("get,0,"+u+"/big?n="+size, ok(data))
		add("open,0,"+u+"/big?n="+size, ok(data))
		add("upload,"+size+","+u+"/echo", ok(data))
		add("chunked,"+size+","+u+"/echo", ok(data))
		add("expect,"+size+","+u+"/echo", ok(data))
	}
	add("par=3", "")
	add("get,0,"+u+"/big?n=12000000", ok(pattern(12000000)))
	want = append(want[:len(want)-2], want[len(want)-1], want[len(want)-1], want[len(want)-1])
	// A server that answers as it reads holds nothing up.
	add("post,3000000,"+u+"/echo?duplex=1", ok(pattern(3000000)))
	add("get,0,"+u+"/say?a=1", ok(nil))
	add("head,0,"+u+"/head", ok(nil))
	add("get,0,"+u+"/status?n=204", h2Line(204, "HTTP/2.0", nil))
	add("get,0,"+u+"/status?n=404", h2Line(404, "HTTP/2.0", nil))
	add("get,0,"+u+"/redirect", ok(pattern(7)))
	add("open,0,"+u+"/redirect", ok(pattern(7)))
	add("get,0,"+u+"/gzip?n=100000", ok(pattern(100000)))
	add("open,0,"+u+"/gzip?n=100000", ok(pattern(100000)))
	add("get,0,"+u+"/hints", ok([]byte("hinted")))
	add("get,0,"+u+"/trailer", ok([]byte("body")))
	// A server that answers without taking the body.
	add("post,5000000,"+u+"/refuse", h2Line(413, "HTTP/2.0", nil))
	add("upload,5000000,"+u+"/refuse", h2Line(413, "HTTP/2.0", nil))
	// Cut-off responses are errors.
	add("get,0,"+u+"/abort", "error: http: the server reset the stream")
	add("open,0,"+u+"/abort", "error: http: the server reset the stream")
	add("part,1000,"+u+"/big?n=10000000", "200 read true")
	add("get,0,"+u+"/big?n=5", ok(pattern(5)))
	got := c.run(args...)
	c.want(got, want...)
	if n := h2Conns(got); n != 1 || s.conns.Load() != 1 {
		t.Errorf("%d connections, the server saw %d: %q", n, s.conns.Load(), got)
	}
	say := " GET " + strings.TrimPrefix(u, "https://") + " yes a=1"
	if !slices.ContainsFunc(got, func(l string) bool { return strings.HasSuffix(l, say) }) {
		t.Errorf("no line ends in %q: %q", say, got)
	}

	c.want(c.run("max=1000", "get,0,"+u+"/big?n=1001", "get,0,"+u+"/big?n=1000", "get,0,"+u+"/gzip?n=2000"),
		"error: http: response body too large", ok(pattern(1000)), "error: http: response body too large")
	c.want(c.run("huge", "post,100000,"+u+"/echo", "get,0,"+u+"/gzip?n=2000", "upload,10,"+u+"/echo", "get,0,"+u+"/big?n=1"),
		ok(pattern(100000)), ok(pattern(2000)), ok(pattern(10)), ok(pattern(1)))
	// CloseIdle, and a connection that the server has closed meanwhile.
	got = c.run("get,0,"+u+"/big", "close", "get,0,"+u+"/big")
	if h2Conns(got) != 2 {
		t.Errorf("after CloseIdle: %q", got)
	}
}

// Deadlines and cancellation reset one stream. A cancellation leaves the
// connection in use; a time limit that passed in silence gives it up.
func TestHTTP2ClientCancel(t *testing.T) {
	c := h2DriverBuild(t)
	s := c.serve(false, 0)
	u := s.url
	ok := h2Line(200, "HTTP/2.0", pattern(9))
	get := "get,0," + u + "/big?n=9"
	got := c.run(get, "timeout=300", "get,0,"+u+"/big?ms=2000", "upload,100,"+u+"/big?ms=2000", "open,0,"+u+"/big?ms=2000", "timeout=30000", get,
		"cancel,200,"+u+"/big?ms=2000", get, "cancelpost,50,"+u+"/echo?ms=2000", get,
		"par=50", "cancel,200,"+u+"/big?ms=3000", get)
	timeout := "error: http: i/o timeout"
	want := []string{ok, timeout, timeout, timeout, ok, "cancelled", ok, "cancelled", ok}
	for range 50 {
		want = append(want, "cancelled")
	}
	c.want(got, append(want, ok)...)
	if h2Conns([]string{got[4], got[6], got[8], got[len(got)-1]}) != 1 {
		t.Errorf("the connection changed: %q", got)
	}
	for start := time.Now(); s.cancelled.Load() < 54 && time.Since(start) < 5*time.Second; time.Sleep(10 * time.Millisecond) {
	}
	if n := s.cancelled.Load(); n != 55 {
		t.Errorf("%d handlers were cancelled, want 55", n)
	}
}

func TestHTTP2ClientConcurrent(t *testing.T) {
	c := h2DriverBuild(t)
	for _, limit := range []int{0, 10} {
		s := c.serve(false, limit)
		start := time.Now()
		got := c.run("par=100", "get,0,"+s.url+"/big?n=100000&ms=300", "par=100", "post,200000,"+s.url+"/echo", "par=30", "chunked,100000,"+s.url+"/echo?duplex=1")
		want := []string{}
		for _, n := range []int{100000, 200000, 100000} {
			k := 100
			if len(want) == 200 {
				k = 30
			}
			for range k {
				want = append(want, h2Line(200, "HTTP/2.0", pattern(n)))
			}
		}
		c.want(got, want...)
		most := 1
		if limit > 0 {
			most = 100/limit + 2
		}
		if n := int(s.conns.Load()); n > most || limit == 0 && n != 1 {
			t.Errorf("limit %d: %d connections", limit, n)
		}
		if d := time.Since(start); d > 20*time.Second {
			t.Errorf("limit %d: %v", limit, d)
		}
	}

	// A server that chooses HTTP/1.1, with everyone waiting on the first dial.
	s := c.serve(true, 0)
	start := time.Now()
	got := c.run("par=50", "get,0,"+s.url+"/big?n=10&ms=500", "get,0,"+s.url+"/big?n=10", "upload,10,"+s.url+"/echo")
	line := h2Line(200, "HTTP/1.1", pattern(10))
	want := []string{}
	for range 52 {
		want = append(want, line)
	}
	c.want(got, want...)
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("HTTP/1.1: %v", d)
	}
	// A dial that fails fails for all who wait for it.
	got = c.run("par=20", "get,0,https://127.0.0.1:1/")
	if len(got) != 20 || !strings.HasPrefix(got[19], "error: ") {
		t.Errorf("no server: %q", got)
	}
}

// Alloy's own server as the peer: its cap on held bodies refuses streams.
func TestHTTP2ClientAlloyServer(t *testing.T) {
	c := h2DriverBuild(t)
	f := h2Build(t)
	addr, _ := f.start(t, "")
	c.ca = f.ca
	u := "https://" + addr
	got := c.run("get,0,"+u+"/big/100000", "post,100000,"+u+"/echo", "upload,100000,"+u+"/pipe", "par=12", "post,6000000,"+u+"/echo", "expect,1000,"+u+"/echo",
		"get,0,"+u+"/close", "get,0,"+u+"/hello", "par=30", "get,0,"+u+"/slow/100", "post,11000000,"+u+"/echo")
	want := []string{h2Line(200, "HTTP/2.0", pattern(100000)), h2Line(200, "HTTP/2.0", pattern(100000)), h2Line(200, "HTTP/2.0", pattern(100000))}
	for range 12 {
		want = append(want, h2Line(200, "HTTP/2.0", pattern(6000000)))
	}
	want = append(want, h2Line(200, "HTTP/2.0", pattern(1000)), h2Line(200, "HTTP/2.0", []byte("bye")), "200 HTTP/2.0 ")
	for range 30 {
		want = append(want, h2Line(200, "HTTP/2.0", []byte("slow")))
	}
	c.want(got, append(want, "413 HTTP/2.0 ")...)
}

// ---- a server of frames ----

// h2Conn is one connection that a test answers by hand.
type h2Conn struct {
	*h2Wire
	n  int // of the connection, from 0
	mu sync.Mutex
}

func (w *h2Conn) reply(id uint32, flags byte, fields ...string) {
	w.send(h2Headers, 4|flags, id, lit(fields...))
}

// request reads up to the next request's HEADERS.
func (w *h2Conn) request() (h2Frame, bool) {
	for {
		f, err := w.read()
		if err != nil {
			return f, false
		}
		if f.kind == h2Headers {
			return f, true
		}
	}
}

// frames serves each connection with serve, after the preface.
func (c h2Client) frames(serve func(w *h2Conn)) string {
	c.t.Helper()
	l, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{c.certificate()}, NextProtos: []string{"h2"}})
	if err != nil {
		c.t.Fatal(err)
	}
	c.t.Cleanup(func() { l.Close() })
	go func() {
		for n := 0; ; n++ {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				conn.SetDeadline(time.Now().Add(20 * time.Second))
				w := &h2Conn{h2Wire: &h2Wire{t: c.t, c: conn, r: bufio.NewReader(conn)}, n: n}
				preface := make([]byte, 24)
				if _, err := io.ReadFull(w.r, preface); err != nil {
					return
				}
				serve(w)
			}()
		}
	}()
	return "https://" + l.Addr().String()
}

// Frames that break the rules on one stream, once its response has begun or has
// ended: an error, and not a request that hangs or a body that is cut short.
func TestHTTP2ClientBadFrames(t *testing.T) {
	c := h2DriverBuild(t)
	u32 := func(v uint32) []byte { return binary.BigEndian.AppendUint32(nil, v) }
	for _, bad := range []struct {
		name string
		send func(w *h2Conn, id uint32)
	}{
		{"a window of 0", func(w *h2Conn, id uint32) { w.send(h2Window, 0, id, u32(0)) }},
		{"a window over the top", func(w *h2Conn, id uint32) { w.send(h2Window, 0, id, u32(0x7fffffff)) }},
		{"a short PRIORITY", func(w *h2Conn, id uint32) { w.send(2, 0, id, u32(0)) }},
		{"HEADERS after the end", func(w *h2Conn, id uint32) {
			w.send(h2Data, 1, id, nil)
			w.reply(id, 1, "a", "b")
		}},
	} {
		u := c.frames(func(w *h2Conn) {
			w.send(h2Settings, 0, 0, nil)
			for {
				f, ok := w.request()
				if !ok {
					return
				}
				b := h2Bytes(h2Headers, 4, f.id, lit(":status", "200"))
				w.c.Write(append(b, h2Bytes(h2Data, 0, f.id, make([]byte, 1000))...))
				bad.send(w, f.id)
			}
		})
		for _, verb := range []string{"get", "open"} {
			got := c.run("timeout=3000", verb+",0,"+u+"/")
			// The whole response may be read before the bad frame comes.
			whole := bad.name == "HEADERS after the end" && strings.HasPrefix(got[0], h2Line(200, "HTTP/2.0", make([]byte, 1000)))
			if !whole && !strings.HasPrefix(got[0], "error: http: the server broke the HTTP/2 protocol on the stream") {
				t.Errorf("%s, %s: %q", verb, bad.name, got)
			}
		}
	}
}

// A response that is held whole gets room for what it announces, in one update,
// but never more than 4 MB ahead of what has come.
func TestHTTP2ClientRoom(t *testing.T) {
	c := h2DriverBuild(t)
	for _, set := range []struct {
		length  string
		pad     int
		updates int
		most    int
	}{{"1000000", 0, 1, 1000000 + 131072}, {"1000000", 255, 1, 1000000 + 131072}, {"300000", 200, 1, 300000 + 131072}, {"263000", 1, 1, 400000},
		{"60000000", 0, 100, 4 << 20}, {"6000000", 255, 100, 4 << 20}, {"", 0, 100, 4 << 20}, {"", 255, 100, 4 << 20}} {
		length, _ := strconv.Atoi(set.length)
		size := length
		if size == 0 {
			size = 9000000
		}
		fault := make(chan string, 1)
		u := c.frames(func(w *h2Conn) {
			w.send(h2Settings, 0, 0, nil)
			f, ok := w.request()
			if !ok {
				return
			}
			fields := []string{":status", "200"}
			if set.length != "" {
				fields = append(fields, "content-length", set.length)
			}
			w.reply(f.id, 0, fields...)
			room, all, sent, updates := 262144, 4<<20, 0, 0 // as the client said before its request
			for sent < size {
				extra := 0
				if set.pad > 0 {
					extra = 1 + set.pad
				}
				if k := min(16384-extra, room-extra, all-extra, size-sent); k > 0 {
					flags := byte(0)
					if sent+k == size {
						flags = 1
					}
					data := make([]byte, k+extra)
					if extra > 0 {
						flags |= 8
						data[0] = byte(set.pad)
					}
					w.send(h2Data, flags, f.id, data)
					room, all, sent = room-k-extra, all-k-extra, sent+k
					continue
				}
				g, err := w.read()
				if err != nil {
					fault <- err.Error()
					return
				}
				if g.kind == h2Window && g.id == 0 {
					all += int(binary.BigEndian.Uint32(g.data))
				} else if g.kind == h2Window {
					room += int(binary.BigEndian.Uint32(g.data))
					updates++
				}
				if room > set.most {
					fault <- fmt.Sprintf("room for %d", room)
					return
				}
			}
			if updates > set.updates {
				fault <- fmt.Sprintf("%d updates", updates)
				return
			}
			fault <- ""
			w.request()
		})
		c.want(c.run("get,0,"+u+"/"), h2Line(200, "HTTP/2.0", make([]byte, size)))
		if got := <-fault; got != "" {
			t.Errorf("length %q, padding %d: %s", set.length, set.pad, got)
		}
	}
}

// Malformed and hostile servers: each gives an error, in bounded time and space.
func TestHTTP2ClientHostile(t *testing.T) {
	c := h2DriverBuild(t)
	u32 := func(v ...uint32) []byte {
		b := []byte{}
		for _, x := range v {
			b = binary.BigEndian.AppendUint32(b, x)
		}
		return b
	}
	drain := func(w *h2Conn) {
		for {
			if _, err := w.read(); err != nil {
				return
			}
		}
	}
	// answer sends SETTINGS, reads the request and does what f says.
	answer := func(f func(w *h2Conn, id uint32)) func(*h2Conn) {
		return func(w *h2Conn) {
			w.send(h2Settings, 0, 0, nil)
			if r, ok := w.request(); ok {
				f(w, r.id)
			}
			drain(w)
		}
	}
	flood := func(kind, flags byte, id uint32, data []byte) func(*h2Conn, uint32) {
		return func(w *h2Conn, _ uint32) {
			b := []byte{}
			for range 1000 {
				b = append(b, h2Bytes(kind, flags, id, data)...)
			}
			for range 100 {
				if _, err := w.c.Write(b); err != nil {
					return
				}
			}
		}
	}
	protocol := "error: http: the server broke the HTTP/2 protocol"
	calm := "error: http: the server sent too much that does nothing"
	malformed := "error: http: malformed response header"
	cases := []struct {
		name  string
		serve func(*h2Conn)
		want  string
	}{
		{"not SETTINGS first", func(w *h2Conn) { w.send(h2Ping, 0, 0, make([]byte, 8)); drain(w) }, protocol},
		{"HTTP/1.1", func(w *h2Conn) { w.c.Write([]byte("HTTP/1.1 400 Bad Request\r\n\r\n")); drain(w) }, "error: http: the server broke"},
		{"closed", func(w *h2Conn) {}, "error: "},
		{"push", answer(func(w *h2Conn, id uint32) { w.send(h2Push, 4, id, u32(2)) }), protocol},
		{"ENABLE_PUSH", func(w *h2Conn) { w.send(h2Settings, 0, 0, []byte{0, 2, 0, 0, 0, 1}); drain(w) }, protocol},
		{"a long frame", answer(func(w *h2Conn, id uint32) { w.send(h2Data, 0, id, make([]byte, 20000)) }), protocol},
		{"HEADERS on a stream never opened", answer(func(w *h2Conn, id uint32) { w.reply(9, 1, ":status", "200") }), protocol},
		{"HEADERS on an even stream", answer(func(w *h2Conn, id uint32) { w.reply(2, 1, ":status", "200") }), protocol},
		{"bad HPACK", answer(func(w *h2Conn, id uint32) { w.send(h2Headers, 5, id, []byte{0xff, 0xff}) }), protocol},
		{"DATA on stream 0", answer(func(w *h2Conn, id uint32) { w.send(h2Data, 0, 0, []byte("x")) }), protocol},
		{"a huge window", answer(func(w *h2Conn, id uint32) { w.send(h2Window, 0, 0, u32(0x7fffffff)) }), protocol},
		{"DATA before HEADERS", answer(func(w *h2Conn, id uint32) { w.send(h2Data, 1, id, []byte("x")) }), "error: http: a response body without a header"},
		{"no status", answer(func(w *h2Conn, id uint32) { w.reply(id, 1, "a", "b") }), malformed},
		{"two statuses", answer(func(w *h2Conn, id uint32) { w.reply(id, 1, ":status", "200", ":status", "200") }), malformed},
		{"a status after a field", answer(func(w *h2Conn, id uint32) { w.reply(id, 1, "a", "b", ":status", "200") }), malformed},
		{"a capital", answer(func(w *h2Conn, id uint32) { w.reply(id, 1, ":status", "200", "X-A", "b") }), malformed},
		{"a line break", answer(func(w *h2Conn, id uint32) { w.reply(id, 1, ":status", "200", "a", "b\r\nc: d") }), malformed},
		{"connection", answer(func(w *h2Conn, id uint32) { w.reply(id, 1, ":status", "200", "connection", "close") }), malformed},
		{"101", answer(func(w *h2Conn, id uint32) { w.reply(id, 0, ":status", "101") }), malformed},
		{"an interim response that ends", answer(func(w *h2Conn, id uint32) { w.reply(id, 1, ":status", "102") }), malformed},
		{"a short body", answer(func(w *h2Conn, id uint32) {
			w.reply(id, 0, ":status", "200", "content-length", "5")
			w.send(h2Data, 1, id, []byte("abc"))
		}), "error: http: the response body doesn't match"},
		{"a long body", answer(func(w *h2Conn, id uint32) {
			w.reply(id, 0, ":status", "200", "content-length", "2")
			w.send(h2Data, 0, id, []byte("abc"))
		}), "error: http: the response body doesn't match"},
		{"no body at all", answer(func(w *h2Conn, id uint32) { w.reply(id, 1, ":status", "200", "content-length", "3") }), malformed},
		{"trailers without an end", answer(func(w *h2Conn, id uint32) {
			w.reply(id, 0, ":status", "200")
			w.reply(id, 0, "a", "b")
		}), "error: http: malformed"},
		{"a cut body", func(w *h2Conn) {
			w.send(h2Settings, 0, 0, nil)
			if r, ok := w.request(); ok {
				w.reply(r.id, 0, ":status", "200")
				w.send(h2Data, 0, r.id, []byte("abc"))
			}
		}, "error: "},
		{"more than the window", func(w *h2Conn) {
			w.send(h2Settings, 0, 0, nil)
			if r, ok := w.request(); ok {
				w.reply(r.id, 0, ":status", "200")
				if other, ok := w.request(); ok {
					for range 20 {
						w.send(h2Data, 0, r.id, make([]byte, 16384))
					}
					w.reply(other.id, 1, ":status", "200")
				}
			}
			drain(w)
		}, "200 HTTP/2.0 0 0 "},
		{"a header list too large", answer(func(w *h2Conn, id uint32) {
			b := append(lit(":status", "200"), 0x40, 1, 'a', 0x7f, 0xa1, 0x1e)
			b = append(b, bytes.Repeat([]byte{'x'}, 4000)...)
			b = append(b, bytes.Repeat([]byte{0xbe}, 100)...)
			w.send(h2Headers, 5, id, b)
		}), "error: http: response header too large"},
		{"endless CONTINUATION", answer(func(w *h2Conn, id uint32) {
			w.send(h2Headers, 0, id, nil)
			flood(h2Continuation, 0, id, make([]byte, 1000))(w, id)
		}), calm},
		{"empty CONTINUATION", answer(func(w *h2Conn, id uint32) {
			w.send(h2Headers, 0, id, nil)
			flood(h2Continuation, 0, id, nil)(w, id)
		}), calm},
		{"PING flood", answer(flood(h2Ping, 0, 0, make([]byte, 8))), calm},
		{"SETTINGS flood", answer(flood(h2Settings, 0, 0, nil)), calm},
		{"empty DATA", answer(func(w *h2Conn, id uint32) {
			w.reply(id, 0, ":status", "200")
			flood(h2Data, 0, id, nil)(w, id)
		}), calm},
		{"interim responses without end", answer(func(w *h2Conn, id uint32) {
			flood(h2Headers, 4, id, lit(":status", "102"))(w, id)
		}), calm},
		{"silence", answer(func(w *h2Conn, id uint32) {}), "error: http: i/o timeout"},
		{"no window for the body", func(w *h2Conn) {
			w.send(h2Settings, 0, 0, []byte{0, 4, 0, 0, 0, 0})
			drain(w)
		}, "error: http: i/o timeout"},
		{"no streams allowed", func(w *h2Conn) {
			w.send(h2Settings, 0, 0, []byte{0, 3, 0, 0, 0, 0})
			for {
				r, ok := w.request()
				if !ok {
					return
				}
				w.send(h2Reset, 0, r.id, u32(7))
			}
		}, "error: http: "},
		{"a negative window", func(w *h2Conn) {
			w.send(h2Settings, 0, 0, nil)
			if r, ok := w.request(); ok {
				w.send(h2Settings, 0, 0, []byte{0, 4, 0, 0, 0, 0})
				time.Sleep(50 * time.Millisecond)
				w.send(h2Window, 0, r.id, u32(1<<20))
				w.send(h2Window, 0, 0, u32(1<<20))
				got := 0
				for {
					f, err := w.read()
					if err != nil {
						return
					}
					if f.kind == h2Data {
						got += len(f.data)
						if f.flags&1 != 0 {
							break
						}
						w.send(h2Window, 0, r.id, u32(uint32(len(f.data))))
						w.send(h2Window, 0, 0, u32(uint32(len(f.data))))
					}
				}
				w.reply(r.id, 1, ":status", "200", "x-say", strconv.Itoa(got))
			}
			drain(w)
		}, "200 HTTP/2.0 0 0  200000"},
	}
	var wg sync.WaitGroup
	for _, k := range cases {
		wg.Add(1)
		u := c.frames(k.serve)
		go func() {
			defer wg.Done()
			op, lines := "get,0,", 1
			switch k.name {
			case "no window for the body", "a negative window":
				op = "post,200000,"
			case "more than the window":
				op, lines = "hold,0,", 2
			}
			got := c.run("timeout=3000", op+u+"/")
			if len(got) != lines || !strings.HasPrefix(got[0], k.want) || lines == 2 && !strings.HasPrefix(got[1], "error: http: the response body") {
				t.Errorf("%s: %q, want %q", k.name, got, k.want)
			}
		}()
	}
	wg.Wait()
}

// What the server did not process is sent again; nothing else is.
func TestHTTP2ClientRetry(t *testing.T) {
	c := h2DriverBuild(t)
	var mu sync.Mutex
	log := []string{}
	note := func(format string, a ...any) {
		mu.Lock()
		defer mu.Unlock()
		log = append(log, fmt.Sprintf(format, a...))
	}
	taken := func() []string {
		mu.Lock()
		defer mu.Unlock()
		out := log
		log = nil
		return out
	}
	ok := h2Line(200, "HTTP/2.0", nil)
	// The first of all requests is met by what first says.
	meet := func(first func(w *h2Conn, id uint32)) string {
		var seen atomic.Int32
		return c.frames(func(w *h2Conn) {
			w.send(h2Settings, 0, 0, nil)
			for {
				r, more := w.request()
				if !more {
					return
				}
				note("conn %d stream %d", w.n, r.id)
				if seen.Add(1) == 1 {
					first(w, r.id)
				} else {
					w.reply(r.id, 1, ":status", "200")
				}
			}
		})
	}
	check := func(what string, got []string, want []string, seen ...string) {
		t.Helper()
		if len(got) != len(want) {
			t.Errorf("%s: %q", what, got)
			return
		}
		for i := range got {
			if !strings.HasPrefix(got[i], want[i]) {
				t.Errorf("%s: %q, want %q", what, got, want)
			}
		}
		if s := taken(); !slices.Equal(s, seen) {
			t.Errorf("%s: the server saw %q, want %q", what, s, seen)
		}
	}
	refuse := func(w *h2Conn, id uint32) { w.send(h2Reset, 0, id, []byte{0, 0, 0, 7}) }
	goaway := func(last uint32) func(*h2Conn, uint32) {
		return func(w *h2Conn, id uint32) {
			w.send(h2GoAway, 0, 0, append(binary.BigEndian.AppendUint32(nil, last), 0, 0, 0, 0))
		}
	}
	cancel := func(w *h2Conn, id uint32) { w.send(h2Reset, 0, id, []byte{0, 0, 0, 8}) }

	u := meet(refuse)
	check("refused", c.run("post,10,"+u+"/"), []string{ok}, "conn 0 stream 1", "conn 0 stream 3")
	u = meet(goaway(0))
	check("above GOAWAY", c.run("post,10,"+u+"/"), []string{ok}, "conn 0 stream 1", "conn 1 stream 1")
	u = meet(func(w *h2Conn, id uint32) { goaway(1)(w, id); w.c.Close() })
	check("below GOAWAY", c.run("post,10,"+u+"/"), []string{"error: "}, "conn 0 stream 1")
	u = meet(cancel)
	check("cancelled", c.run("get,0,"+u+"/"), []string{"error: http: the server reset the stream (error 8)"}, "conn 0 stream 1")
	u = meet(refuse)
	check("a streamed body", c.run("upload,10,"+u+"/"), []string{"error: http: the server reset the stream (error 7)"}, "conn 0 stream 1")

	// A connection lost with no answer: as for HTTP/1.1, only what may be sent
	// twice, and only on a connection that had been used.
	lost := func() string {
		var seen atomic.Int32
		return c.frames(func(w *h2Conn) {
			w.send(h2Settings, 0, 0, nil)
			for {
				r, more := w.request()
				if !more {
					return
				}
				note("conn %d stream %d", w.n, r.id)
				if seen.Add(1) == 2 {
					w.c.Close()
					return
				}
				w.reply(r.id, 1, ":status", "200")
			}
		})
	}
	u = lost()
	check("lost GET", c.run("get,0,"+u+"/", "get,0,"+u+"/"), []string{ok, ok}, "conn 0 stream 1", "conn 0 stream 3", "conn 1 stream 1")
	u = lost()
	check("lost POST", c.run("get,0,"+u+"/", "post,1,"+u+"/"), []string{ok, "error: "}, "conn 0 stream 1", "conn 0 stream 3")

	// A server that left while the connection was idle is found out first.
	u = c.frames(func(w *h2Conn) {
		w.send(h2Settings, 0, 0, nil)
		if r, more := w.request(); more {
			note("conn %d stream %d", w.n, r.id)
			w.reply(r.id, 1, ":status", "200")
			w.send(h2GoAway, 0, 0, []byte{0, 0, 0, 1, 0, 0, 0, 0})
		}
	})
	check("idle, then GOAWAY", c.run("get,0,"+u+"/", "sleep=300", "post,1,"+u+"/"), []string{ok, ok}, "conn 0 stream 1", "conn 1 stream 1")

	// A connection that goes silent is asked before it is used again.
	u = c.frames(func(w *h2Conn) {
		w.send(h2Settings, 0, 0, nil)
		for {
			r, more := w.request()
			if !more {
				return
			}
			note("conn %d stream %d", w.n, r.id)
			if w.n > 0 {
				w.reply(r.id, 1, ":status", "200")
			}
		}
	})
	check("silent", c.run("timeout=1500", "get,0,"+u+"/", "get,0,"+u+"/"), []string{"error: http: i/o timeout", ok}, "conn 0 stream 1", "conn 1 stream 1")

	// The limit of streams lowered while requests run.
	var open, most atomic.Int32
	u = c.frames(func(w *h2Conn) {
		w.send(h2Settings, 0, 0, nil)
		served := 0
		for {
			r, more := w.request()
			if !more {
				return
			}
			served++
			if served == 1 {
				w.send(h2Settings, 0, 0, []byte{0, 3, 0, 0, 0, 1})
				w.reply(r.id, 1, ":status", "200")
				continue
			}
			if w.n == 0 {
				if n := open.Add(1); n > most.Load() {
					most.Store(n)
				}
			}
			go func() {
				time.Sleep(200 * time.Millisecond)
				if w.n == 0 {
					open.Add(-1)
				}
				w.mu.Lock()
				defer w.mu.Unlock()
				w.reply(r.id, 1, ":status", "200")
			}()
		}
	})
	got := c.run("get,0,"+u+"/", "par=5", "get,0,"+u+"/")
	check("a lower limit", got, []string{ok, ok, ok, ok, ok, ok})
	if most.Load() != 1 {
		t.Errorf("%d streams at once on a connection that allows 1", most.Load())
	}
}

// A request's time limit is its own: a connection that is dead, or takes
// nothing, or wants no more of a body, costs no request more than that.
func TestHTTP2ClientStuck(t *testing.T) {
	c := h2DriverBuild(t)
	var wg sync.WaitGroup
	defer wg.Wait()
	each := func(f func()) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			f()
		}()
	}
	// server answers each HEADERS with reply, and each PING.
	server := func(reply func(w *h2Conn, id uint32), other func(w *h2Conn, f h2Frame)) func(*h2Conn) {
		return func(w *h2Conn) {
			w.send(h2Settings, 0, 0, nil)
			for {
				f, err := w.read()
				if err != nil {
					return
				}
				switch {
				case f.kind == h2Headers:
					reply(w, f.id)
				case f.kind == h2Ping && f.flags&1 == 0:
					w.mu.Lock()
					w.send(h2Ping, 1, 0, f.data)
					w.mu.Unlock()
				case other != nil:
					other(w, f)
				}
			}
		}
	}

	// One that goes silent is left, while requests keep coming.
	var seen atomic.Int32
	dead := c.frames(server(func(w *h2Conn, id uint32) {
		if w.n > 0 || seen.Add(1) <= 3 {
			w.reply(id, 1, ":status", "200")
		}
	}, nil))
	each(func() {
		got := c.run("timeout=1000", "every=150", "get,0,"+dead+"/")
		failed := 0
		for _, l := range got {
			if strings.HasPrefix(l, "error") {
				failed++
			}
		}
		if len(got) != 150 || failed > 90 {
			t.Errorf("a dead connection: %d of %d failed", failed, len(got))
		}
	})

	// One that is only slow doesn't get a connection for every request.
	var conns atomic.Int32
	slow := c.frames(server(func(w *h2Conn, id uint32) {
		if id == 1 {
			conns.Add(1)
		}
		go func() {
			time.Sleep(1500 * time.Millisecond)
			w.mu.Lock()
			defer w.mu.Unlock()
			w.reply(id, 1, ":status", "200")
		}()
	}, nil))
	each(func() {
		c.run("timeout=1000", "every=150", "get,0,"+slow+"/")
		if n := conns.Load(); n > 8 {
			t.Errorf("a slow server: %d connections", n)
		}
	})

	// One that takes nothing: neither the reset nor the dropping of the
	// connection, after GOAWAY, waits for it.
	for _, goaway := range []bool{true, false} {
		u := c.frames(func(w *h2Conn) {
			w.send(h2Settings, 0, 0, []byte{0, 4, 0x40, 0, 0, 0})
			w.send(h2Window, 0, 0, []byte{0x40, 0, 0, 0})
			r, ok := w.request()
			if !ok {
				return
			}
			if w.n > 0 {
				w.reply(r.id, 1, ":status", "200")
			}
			time.Sleep(500 * time.Millisecond)
			if goaway {
				w.send(h2GoAway, 0, 0, []byte{0, 0, 0, 1, 0, 0, 0, 0})
			}
			time.Sleep(8 * time.Second)
		})
		each(func() {
			if goaway {
				c.want(c.run("timeout=1000", "cancelpost,300,"+u+"/", "sleep=500", "within=900", "get,0,"+u+"/"),
					"cancelled", "200 HTTP/2.0 ")
			} else {
				c.want(c.run("timeout=2000", "cancelpost,300,"+u+"/", "within=2700", "get,0,"+u+"/"),
					"cancelled", "error: http: i/o timeout")
			}
		})
	}

	// A whole response to a body that is never read: the rest is not sent, the
	// stream is reset and the connection stays.
	var resets atomic.Int32
	early := c.frames(server(func(w *h2Conn, id uint32) {
		w.reply(id, 0, ":status", "200")
		w.send(h2Data, 1, id, []byte("ok"))
	}, func(w *h2Conn, f h2Frame) {
		if f.kind == h2Reset && w.n == 0 {
			resets.Add(1)
		}
	}))
	each(func() {
		ok := h2Line(200, "HTTP/2.0", []byte("ok"))
		c.want(c.run("timeout=4000", "post,300000,"+early+"/", "timeout=600", "upload,300000,"+early+"/", "chunked,300000,"+early+"/", "get,0,"+early+"/", "sleep=200"),
			ok, ok, ok, ok)
		if n := resets.Load(); n != 3 {
			t.Errorf("%d streams reset, want 3", n)
		}
	})
	// A whole response from a server that still takes the body: all of it goes.
	var took atomic.Int32
	taking := c.frames(server(func(w *h2Conn, id uint32) {
		w.reply(id, 0, ":status", "200")
		w.send(h2Data, 1, id, []byte("ok"))
	}, func(w *h2Conn, f h2Frame) {
		if f.kind == h2Data && len(f.data) > 0 {
			took.Add(int32(len(f.data)))
			more := binary.BigEndian.AppendUint32(nil, uint32(len(f.data)))
			w.send(h2Window, 0, f.id, more)
			w.send(h2Window, 0, 0, more)
		}
	}))
	each(func() {
		ok := h2Line(200, "HTTP/2.0", []byte("ok"))
		c.want(c.run("post,500000,"+taking+"/", "upload,500000,"+taking+"/", "chunked,500000,"+taking+"/", "sleep=300"), ok, ok, ok)
		if n := took.Load(); n != 1500000 {
			t.Errorf("the server got %d bytes of 1500000", n)
		}
	})

	// Connections that die together cost no later request anything, even ones
	// that were heard from after the request began.
	gone := c.frames(func(w *h2Conn) {
		w.send(h2Settings, 0, 0, []byte{0, 3, 0, 0, 0, 1})
		for {
			r, ok := w.request()
			if !ok {
				return
			}
			if w.n < 3 {
				w.send(h2Settings, 1, 0, nil)
				io.Copy(io.Discard, w.r)
				return
			}
			w.reply(r.id, 1, ":status", "200")
		}
	})
	each(func() {
		timeout, ok := "error: http: i/o timeout", h2Line(200, "HTTP/2.0", nil)
		c.want(c.run("timeout=1000", "par=3", "get,0,"+gone+"/", "get,0,"+gone+"/", "get,0,"+gone+"/"),
			timeout, timeout, timeout, ok, ok)
	})
}

// What an error is survives the connection's shared state.
func TestHTTP2ClientKinds(t *testing.T) {
	c := h2DriverBuild(t)
	u32 := func(v uint32) []byte { return binary.BigEndian.AppendUint32(nil, v) }
	drain := func(w *h2Conn) {
		for {
			if _, err := w.read(); err != nil {
				return
			}
		}
	}
	for _, k := range []struct {
		name  string
		serve func(w *h2Conn)
		want  string
	}{
		{"closed", func(w *h2Conn) { w.request() }, "EOF false: http: the server closed the connection"},
		{"closed in the body", func(w *h2Conn) {
			if r, ok := w.request(); ok {
				w.reply(r.id, 0, ":status", "200")
				w.send(h2Data, 0, r.id, []byte("some"))
			}
		}, "EOF false"},
		{"silence", func(w *h2Conn) { drain(w) }, "Timeout true"},
		{"a body too large", func(w *h2Conn) {
			if r, ok := w.request(); ok {
				w.reply(r.id, 0, ":status", "200", "content-length", "2000")
				drain(w)
			}
		}, "TooLarge false"},
		{"reset", func(w *h2Conn) {
			if r, ok := w.request(); ok {
				w.send(h2Reset, 0, r.id, u32(8))
				drain(w)
			}
		}, "Other false: http: the server reset the stream (error 8)"},
	} {
		u := c.frames(func(w *h2Conn) {
			w.send(h2Settings, 0, 0, nil)
			k.serve(w)
		})
		if got := c.run("timeout=1000", "max=1000", "kind,0,"+u+"/"); len(got) != 1 || !strings.HasPrefix(got[0], k.want) {
			t.Errorf("%s: %q, want %q", k.name, got, k.want)
		}
	}
}
