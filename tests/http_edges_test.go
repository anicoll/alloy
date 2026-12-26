package tests

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The corners of HTTP/1.1 where two programs on one connection can come to
// disagree, and the limits on connections: issue #278.

const edgeServer = `package main

import (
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
	s.ReadHeaderTimeout = 2 * time.Second
	s.Handle("GET /{p...}", func(r http.Request, w mut http.ResponseWriter) Result[void] {
		fmt.Fprintf(w, "%s %s?%s host=%s x=%s %s", r.Method, r.Path, r.Query, r.Header("Host"), r.Header("X-A"), r.Header("X-B"))
		return Ok()
	})
	s.Handle("OPTIONS /{rest...}", func(r http.Request, w mut http.ResponseWriter) Result[void] {
		fmt.Fprintf(w, "options %s", r.Path)
		return Ok()
	})
	s.Handle("GET /status/{n}", func(r http.Request, w mut http.ResponseWriter) Result[void] {
		n := strconv.Atoi(r.Param("n"))?
		if r.Query == "error" {
			w.Error(n, "body")
			return Ok()
		}
		w.WriteHeader(n)
		if r.Query == "flush" {
			w.Flush()?
		}
		w.WriteString("body")
		return Ok()
	})
	// Pieces of these sizes, each flushed.
	s.Handle("GET /pieces/{sizes}", func(r http.Request, w mut http.ResponseWriter) Result[void] {
		for _, f := range strings.Split(r.Param("sizes"), ",") {
			n := strconv.Atoi(f)?
			if r.Query == "write" {
				data := make([]byte, n)
				for i := 0; i < n; i++ {
					data[i] = 'z'
				}
				w.Write(data)?
			} else {
				w.WriteString(strings.Repeat("z", n))
			}
			w.Flush()?
		}
		return Ok()
	})
	s.Handle("POST /count", func(r http.Request, w mut http.ResponseWriter) Result[void] {
		fmt.Fprintf(w, "%d", len(r.Body))
		return Ok()
	})
	s.HandleStream("POST /stream", func(r http.Request, body mut http.BodyReader, w mut http.ResponseWriter) Result[void] {
		buf := make([]byte, 1000)
		n := 0
		for {
			k := body.Read(buf)?
			if k == 0 {
				break
			}
			n += k
		}
		fmt.Fprintf(w, "%d", n)
		return Ok()
	})
	if len(os.Args) > 2 {
		s.MaxConns = strconv.Atoi(os.Args[2])?
		s.MaxConnsPerIP = strconv.Atoi(os.Args[3])?
	}
	l := net.Listen("tcp", os.Args[1])?
	_ = os.Stdout.WriteString(l.Addr() + "\n")?
	return s.ServeUntil(l, signal.Notify(os.SIGTERM))
}
`

func TestHTTPEdges(t *testing.T) {
	bin := buildAlloy(t, edgeServer)
	addr, _ := startServer(t, bin, "127.0.0.1:0")
	next := "GET /next HTTP/1.1\r\nHost: n\r\n\r\n"
	nextIs := "GET /next? host=n x= "
	get := func(target, header string) string {
		return "GET " + target + " HTTP/1.1\r\n" + header + "\r\n"
	}
	// served sends a request and another: both must get their own answer.
	served := func(t *testing.T, request string, status int, body string) {
		t.Helper()
		w := dialWire(t, addr)
		w.send(request + next)
		w.expect(status, body)
		w.expect(200, nextIs)
	}
	refused := func(t *testing.T, request string, status int) {
		t.Helper()
		w := dialWire(t, addr)
		w.send(request + next)
		if s, _, closes := w.answer("GET"); s != status || !closes {
			t.Fatalf("%d, closes %v, for %.200q", s, closes, request)
		}
		w.closed()
	}

	t.Run("status", func(t *testing.T) {
		for _, how := range []string{"", "?flush", "?error"} {
			for _, n := range []int{100, 101, 103, 199} {
				w := dialWire(t, addr)
				w.send(get(fmt.Sprintf("/status/%d%s", n, how), "Host: a\r\n") + next)
				if s, b, _ := w.answer("GET"); s != 500 || !strings.HasPrefix(b, "body") {
					t.Fatalf("%d%s: %d %q", n, how, s, b)
				}
				w.expect(200, nextIs)
			}
			served(t, get("/status/205"+how, "Host: a\r\n"), 205, "")
			served(t, get("/status/204"+how, "Host: a\r\n"), 204, "")
		}
		served(t, get("/status/1000?error", "Host: a\r\n"), 500, "body\n")
	})
	t.Run("connection", func(t *testing.T) {
		for _, h := range []string{"close|keep-alive", "keep-alive|close", "x, close|keep-alive", "Close|x"} {
			a, b, _ := strings.Cut(h, "|")
			w := dialWire(t, addr)
			w.send(get("/", "Host: a\r\nConnection: "+a+"\r\nConnection: "+b+"\r\n") + next)
			if s, _, closes := w.answer("GET"); s != 200 || !closes {
				t.Fatal(h, s, closes)
			}
			w.closed()
		}
		served(t, get("/", "Host: a\r\nConnection: keep-alive\r\n"), 200, "GET /? host=a x= ")
	})
	t.Run("host", func(t *testing.T) {
		for _, h := range []string{"", "a", "a.b-c_d.", "a:", "a:80", "a:65535", "1.2.3.4:1", "[::1]", "[::1]:80", "[::ffff:1.2.3.4]:8", "a%2Db", "a,b;c=(d)!$&'*+~"} {
			served(t, get("/", "Host: "+h+"\r\n"), 200, "GET /? host="+h+" x= ")
		}
		for _, h := range []string{"a b", "a/b", "a\\b", "a?b", "a#b", "u@a", "a:x", "a:-1", "a:65536", "a:1:2", ":x", "::1", "[::1", "[]", "[::1]x", "[::g]", "a%", "a%2", "a%zz", "a\xffb", "a\"b", "<a>", "a|b", "a^b", "a`b", "{a}"} {
			refused(t, get("/", "Host: "+h+"\r\n"), 400)
			refused(t, "GET / HTTP/1.0\r\nHost: "+h+"\r\n\r\n", 400)
		}
		refused(t, get("/", ""), 400)
		refused(t, get("/", "Host: a\r\nHost: a\r\n"), 400)
	})
	t.Run("absolute target", func(t *testing.T) {
		h := "X-A: 1\r\nHost: a\r\nX-B: 2\r\n"
		for target, want := range map[string]string{
			"http://b/":         "GET /? host=b x=1 2",
			"http://b:81/c?d=e": "GET /c?d=e host=b:81 x=1 2",
			"HTTP://b/c":        "GET /c? host=b x=1 2",
			"https://b/c":       "GET /c? host=b x=1 2",
			"http://b":          "GET /? host=b x=1 2",
			"http://b?d=/e?f":   "GET /?d=/e?f host=b x=1 2",
			"http://[::1]:8/c":  "GET /c? host=[::1]:8 x=1 2",
		} {
			served(t, get(target, h), 200, want)
		}
		served(t, "OPTIONS http://b HTTP/1.1\r\n"+h+"\r\n", 200, "options *")
		served(t, "OPTIONS http://b/ HTTP/1.1\r\n"+h+"\r\n", 200, "options /")
		for _, target := range []string{"http:///c", "http://", "http://?q", "http://:80/", "http://:/", "http://u@b/", "http://b:x/", "http://b\\c/", "ftp://b/", "http:/b", "b/c"} {
			refused(t, get(target, h), 400)
		}
		// The Host header has to be there and right all the same.
		refused(t, get("http://b/", ""), 400)
		refused(t, get("http://b/", "Host: a b\r\n"), 400)
		refused(t, get("http://b/", "Host: b\r\nHost: b\r\n"), 400)
	})
	t.Run("empty line", func(t *testing.T) {
		served(t, "\r\n"+get("/", "Host: a\r\n"), 200, "GET /? host=a x= ")
		served(t, post("/count", "Content-Length: 2\r\n", "ab\r\n"), 200, "2")
		refused(t, "\r\n\r\n"+get("/", "Host: a\r\n"), 400)
		refused(t, "\n"+get("/", "Host: a\r\n"), 400)
		refused(t, "\r"+get("/", "Host: a\r\n"), 400)
		// Cut in every place, and one before each request.
		w := dialWire(t, addr)
		for i := 0; i < 2; i++ {
			for _, b := range []byte("\r\n" + next) {
				w.send(string(b))
				time.Sleep(200 * time.Microsecond)
			}
			w.expect(200, nextIs)
		}
		// On its own it starts no request, whose time limit would then run.
		w = dialWire(t, addr)
		w.send(next + "\r")
		w.expect(200, nextIs)
		time.Sleep(20 * time.Millisecond)
		w.send("\n")
		w.c.SetReadDeadline(time.Now().Add(2500 * time.Millisecond))
		if b, err := w.r.ReadByte(); err == nil {
			t.Fatalf("an answer to an empty line: %q", b)
		} else if e, ok := err.(net.Error); !ok || !e.Timeout() {
			t.Fatal(err)
		}
		w.c.SetReadDeadline(time.Now().Add(10 * time.Second))
		w.r.Reset(w.c)
		w.send(next)
		w.expect(200, nextIs)
		w = dialWire(t, addr)
		w.send(next + "\r\n" + next + "\r\n" + next)
		for i := 0; i < 3; i++ {
			w.expect(200, nextIs)
		}
	})
	t.Run("header values", func(t *testing.T) {
		// Of every length, so that a bad byte falls on each place of a word.
		for n := 0; n < 40; n++ {
			v := strings.Repeat("v", n)
			served(t, get("/", "Host: a\r\nX-A:  "+v+"\t \r\nX-B: "+v+"\xe9~\r\n"), 200, "GET /? host=a x="+v+" "+v+"\xe9~")
			for _, bad := range []string{"\x00", "\x01", "\x1f", "\x7f", "\n", "\r"} {
				refused(t, get("/", "Host: a\r\nX-A: "+v+bad+"vvvvvvvvvvvvvvvv\r\n"), 400)
			}
			served(t, get("/", "Host: a\r\nX-A: "+v+" \tv\r\n"), 200, "GET /? host=a x="+strings.TrimLeft(v+" \tv", " \t")+" ")
		}
	})
	for _, path := range []string{"/count", "/stream"} {
		body := func(s string) string { return post(path, "Transfer-Encoding: chunked\r\n", s) }
		t.Run("trailers "+path, func(t *testing.T) {
			served(t, body("2\r\nab\r\n0\r\nA: b\r\nC-D:\r\n\r\n"), 200, "2")
			for _, bad := range []string{"no colon", " A: b", "A: b\r\n c", "A : b", ": b", "A: b\x00", "A: b\rc"} {
				refused(t, body("2\r\nab\r\n0\r\n"+bad+"\r\n\r\n"), 400)
			}
		})
		t.Run("chunk framing "+path, func(t *testing.T) {
			served(t, body(strings.Repeat("1\r\na\r\n", 50000)+"0\r\n\r\n"), 200, "50000")
			served(t, body(strings.Repeat("1;x=yzyzyz\r\na\r\n", 50000)+"0\r\n\r\n"), 200, "50000")
			ext := ";" + strings.Repeat("e", 2000)
			served(t, body("1"+ext+"\r\na\r\n1"+ext+"\r\na\r\n0\r\n\r\n"), 200, "2")
			big := strings.Repeat("b", 2000)
			served(t, body(strings.Repeat("7d0"+ext+"\r\n"+big+"\r\n", 50)+"0\r\n\r\n"), 200, "100000")
			refused(t, body(strings.Repeat("1"+ext+"\r\na\r\n", 9)+"0\r\n\r\n"), 400)
			// A size over any limit isn't taken for credit.
			refused(t, body("7fffffffffffff\r\n"), 413)
			refused(t, body("ffffffffffffffffffff\r\n"), 413)
		})
	}
	t.Run("pieces", func(t *testing.T) {
		for _, how := range []string{"", "?write"} {
			for _, sizes := range []string{"0", "1", "5,0,7", "4095,4096,4097", "16,65536,1", "65537,3", "200000,70000"} {
				total := 0
				for _, f := range strings.Split(sizes, ",") {
					n := 0
					fmt.Sscan(f, &n)
					total += n
				}
				served(t, get("/pieces/"+sizes+how, "Host: a\r\n"), 200, strings.Repeat("z", total))
				// HTTP/1.0 has no chunks: the end of the connection is the end.
				w := dialWire(t, addr)
				w.send("GET /pieces/" + sizes + how + " HTTP/1.0\r\nConnection: keep-alive\r\n\r\n")
				if s, b, closes := w.answer("GET"); s != 200 || !closes || b != strings.Repeat("z", total) {
					t.Fatal(sizes, how, s, closes, len(b))
				}
			}
		}
	})
}

func TestHTTPConnLimits(t *testing.T) {
	bin := buildAlloy(t, edgeServer)
	request := "GET / HTTP/1.1\r\nHost: a\r\n\r\n"
	from := func(t *testing.T, ip, addr string) *wire {
		t.Helper()
		d := net.Dialer{LocalAddr: &net.TCPAddr{IP: net.ParseIP(ip)}, Timeout: 10 * time.Second}
		c, err := d.Dial("tcp", addr)
		if err != nil {
			t.Skip(err) // only Linux has all of 127.0.0.0/8
		}
		t.Cleanup(func() { c.Close() })
		c.SetDeadline(time.Now().Add(20 * time.Second))
		return &wire{t, c, bufio.NewReader(c)}
	}
	ask := func(w *wire) {
		w.t.Helper()
		w.send(request)
		if s, _, _ := w.answer("GET"); s != 200 {
			w.t.Fatal(s)
		}
	}
	t.Run("the longest idle gives way", func(t *testing.T) {
		addr, _ := startServer(t, bin, "127.0.0.1:0", "3", "0")
		// One in the middle of a request is not idle, however long it takes.
		busy := dialWire(t, addr)
		busy.send(request[:20])
		time.Sleep(50 * time.Millisecond)
		var idle []*wire
		for i := 0; i < 6; i++ {
			w := dialWire(t, addr)
			ask(w)
			idle = append(idle, w)
			time.Sleep(20 * time.Millisecond)
		}
		for _, w := range idle[:4] {
			w.closed()
		}
		ask(idle[4])
		ask(idle[5])
		busy.send(request[20:])
		if s, _, _ := busy.answer("GET"); s != 200 {
			t.Fatal(s)
		}
	})
	t.Run("new ones get time for their first request", func(t *testing.T) {
		addr, _ := startServer(t, bin, "127.0.0.1:0", "4", "0")
		done := make(chan error, 60)
		for i := 0; i < cap(done); i++ {
			go func() {
				done <- func() error {
					c, err := net.Dial("tcp", addr)
					if err != nil {
						return err
					}
					defer c.Close()
					c.SetDeadline(time.Now().Add(20 * time.Second))
					time.Sleep(20 * time.Millisecond)
					io.WriteString(c, "GET / HTTP/1.1\r\nHost: a\r\nConnection: close\r\n\r\n")
					b, err := io.ReadAll(c)
					if err != nil || !strings.HasPrefix(string(b), "HTTP/1.1 200 ") {
						return fmt.Errorf("%q %v", b, err)
					}
					return nil
				}()
			}()
		}
		for i := 0; i < cap(done); i++ {
			if err := <-done; err != nil {
				t.Error(err)
			}
		}
	})
	t.Run("silent ones don't keep a place", func(t *testing.T) {
		addr, _ := startServer(t, bin, "127.0.0.1:0", "2", "0")
		a := dialWire(t, addr)
		time.Sleep(50 * time.Millisecond)
		dialWire(t, addr)
		time.Sleep(50 * time.Millisecond)
		started := time.Now()
		ask(dialWire(t, addr))
		if d := time.Since(started); d > 5*time.Second {
			t.Fatal(d)
		}
		a.closed()
	})
	t.Run("a request that arrives meanwhile is whole", func(t *testing.T) {
		addr, _ := startServer(t, bin, "127.0.0.1:0", "1", "0")
		for i := 0; i < 200; i++ {
			w := dialWire(t, addr)
			ask(w)
			go func() {
				if c, err := net.Dial("tcp", addr); err == nil {
					time.Sleep(5 * time.Millisecond)
					c.Close()
				}
			}()
			time.Sleep(time.Duration(i%20) * 50 * time.Microsecond)
			io.WriteString(w.c, "POST /count HTTP/1.1\r\nHost: a\r\nContent-Length: 2\r\n\r\n")
			time.Sleep(2 * time.Millisecond)
			io.WriteString(w.c, "ab")
			// Served or closed, but not told that it was cut short.
			if line, err := w.r.ReadString('\n'); err == nil && line != "HTTP/1.1 200 OK\r\n" {
				t.Fatal(line)
			}
			w.c.Close()
		}
	})
	t.Run("busy ones don't", func(t *testing.T) {
		addr, _ := startServer(t, bin, "127.0.0.1:0", "1", "0")
		busy := dialWire(t, addr)
		busy.send(request[:20])
		time.Sleep(50 * time.Millisecond)
		w := dialWire(t, addr)
		w.send(request)
		w.c.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
		if b, err := w.r.ReadByte(); err == nil {
			t.Fatalf("a second connection was served: %q", b)
		} else if e, ok := err.(net.Error); !ok || !e.Timeout() {
			t.Fatal(err)
		}
		w.c.SetReadDeadline(time.Now().Add(10 * time.Second))
		busy.send(request[20:])
		if s, _, _ := busy.answer("GET"); s != 200 {
			t.Fatal(s)
		}
		w.r.Reset(w.c)
		if s, _, _ := w.answer("GET"); s != 200 {
			t.Fatal(s)
		}
	})
	t.Run("per address", func(t *testing.T) {
		addr, _ := startServer(t, bin, "127.0.0.1:0", "0", "2")
		a, b := from(t, "127.0.0.1", addr), from(t, "127.0.0.1", addr)
		ask(a)
		ask(b)
		from(t, "127.0.0.1", addr).closed()
		ask(from(t, "127.0.0.2", addr))
		ask(a)
		// A place comes back once its connection has ended.
		a.c.Close()
		time.Sleep(100 * time.Millisecond)
		ask(from(t, "127.0.0.1", addr))
		from(t, "127.0.0.1", addr).closed()
	})
	t.Run("IPv6", func(t *testing.T) {
		l, err := net.Listen("tcp", "[::1]:0")
		if err != nil {
			t.Skip(err)
		}
		l.Close()
		addr, _ := startServer(t, bin, "[::]:0", "0", "1")
		_, port, _ := net.SplitHostPort(addr)
		six := from(t, "::1", "[::1]:"+port)
		ask(six)
		from(t, "::1", "[::1]:"+port).closed()
		// The IPv4 clients of such a listener count one by one.
		four := from(t, "127.0.0.1", "127.0.0.1:"+port)
		ask(four)
		from(t, "127.0.0.1", "127.0.0.1:"+port).closed()
		ask(from(t, "127.0.0.2", "127.0.0.1:"+port))
	})
}

const edgeClient = `package main

import (
	"fmt"
	"http"
	"os"
)

func main() {
	c := http.NewClient()
	for _, path := range os.Args[2:] {
		match c.Get(os.Args[1] + path) {
			Ok(r) => fmt.Println(path, r.Status, r.Text())
			Err(e) => fmt.Println(path, e.message())
		}
	}
}
`

// A request that has begun to arrive when the server is told to stop is answered,
// or its connection is closed. It is not told that it was cut short: a client
// sends a request again for the one, but takes the other as final.
func TestHTTPStopWhole(t *testing.T) {
	bin := buildAlloy(t, edgeServer)
	const conns = 40
	for round := 0; round < 12; round++ {
		addr, pid := startServer(t, bin, "127.0.0.1:0", "0", "0")
		var idle []*wire
		for i := 0; i < conns; i++ {
			w := dialWire(t, addr)
			w.send("GET / HTTP/1.1\r\nHost: a\r\n\r\n")
			if s, _, _ := w.answer("GET"); s != 200 {
				t.Fatal(s)
			}
			idle = append(idle, w)
		}
		got := make(chan string, conns)
		for i, w := range idle {
			go func() {
				// The server looks for the signal every 20 ms.
				time.Sleep(time.Duration(i) * 25 * time.Millisecond / conns)
				io.WriteString(w.c, "POST /count HTTP/1.1\r\nHost: a\r\nContent-Length: 2\r\n\r\n")
				time.Sleep(2 * time.Millisecond)
				io.WriteString(w.c, "ab")
				line, err := w.r.ReadString('\n')
				if err != nil {
					line = ""
				}
				got <- line
			}()
		}
		if err := syscall.Kill(pid, syscall.SIGTERM); err != nil {
			t.Fatal(err)
		}
		for range idle {
			if line := <-got; line != "" && line != "HTTP/1.1 200 OK\r\n" {
				t.Errorf("round %d: %q", round, line)
			}
		}
		// It has stopped once it no longer listens and has closed what was idle.
		for _, w := range idle {
			if _, err := io.Copy(io.Discard, w.r); err != nil && !errors.Is(err, syscall.ECONNRESET) {
				t.Fatalf("round %d: the server goes on: %v", round, err)
			}
		}
	}
}

// The client against a peer that answers just what the test says.
func TestHTTPClientEdges(t *testing.T) {
	bin := buildAlloy(t, edgeClient)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	ok := "HTTP/1.1 200 OK\r\nContent-Length: 1\r\n"
	go func() {
		for id := 1; ; id++ {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				r := bufio.NewReader(c)
				for {
					line, err := r.ReadString('\n')
					if err != nil {
						return
					}
					for {
						if h, err := r.ReadString('\n'); err != nil || h == "\r\n" {
							break
						}
					}
					answer := ok + "\r\n" + fmt.Sprint(id)
					switch strings.Fields(line)[1] {
					case "/101":
						answer = "HTTP/1.1 101 Switching Protocols\r\n\r\n"
					case "/close":
						answer = ok + "Connection: x\r\nConnection: close\r\n\r\n" + fmt.Sprint(id)
					case "/hints":
						answer = strings.Repeat("HTTP/1.1 103 Early Hints\r\nLink: <a>\r\n\r\n", 20) + answer
					case "/endless":
						answer = strings.Repeat("HTTP/1.1 103 Early Hints\r\n\r\n", 200) + answer
					}
					if _, err := io.WriteString(c, answer); err != nil {
						return
					}
				}
			}()
		}
	}()
	out, err := exec.Command(bin, "http://"+l.Addr().String(), "/a", "/hints", "/101", "/b", "/close", "/c", "/endless", "/d").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	// The body is the number of the connection.
	want := "/a 200 1\n/hints 200 1\n/101 101 \n/b 200 2\n/close 200 2\n/c 200 3\n/endless http: too many interim responses\n/d 200 4\n"
	if string(out) != want {
		t.Errorf("got:\n%swant:\n%s", out, want)
	}
}
