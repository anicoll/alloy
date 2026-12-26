package tests

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func gunzip(t *testing.T, data []byte) string {
	t.Helper()
	z, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("%v: %q", err, data)
	}
	out, err := io.ReadAll(z)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// The server compresses only when asked to, and only what it should.
func TestHTTPServerGzip(t *testing.T) {
	bin := buildAlloy(t, `package main

import (
	"fmt"
	"http"
	"net"
	"os"
	"strings"
	"time"
)

func text() string {
	return strings.Repeat("some text to compress. ", 200)
}

func main() Result[void] {
	srv := http.NewServer()
	srv.Compress = len(os.Args) > 1
	srv.Handle("/{kind}", func(r http.Request, w mut http.ResponseWriter) Result[void] {
		kind := r.Param("kind").clone()
		if kind == "small" {
			w.WriteString("small")
			return Ok()
		}
		if kind == "json" {
			w.SetHeader("Content-Type", "application/json; charset=utf-8")
		}
		if kind == "png" {
			w.SetHeader("Content-Type", "image/png")
		}
		if kind == "weak" {
			w.SetHeader("ETag", "W/\"a\"")
		}
		if kind == "strong" {
			w.SetHeader("ETag", "\"a\"")
		}
		if kind == "range" {
			w.WriteHeader(206)
			w.SetHeader("Content-Range", "bytes 0-4599/9000")
		}
		if kind == "keep" {
			w.SetHeader("Cache-Control", "public, no-transform")
		}
		if kind == "own" {
			w.SetHeader("Content-Encoding", "br")
		}
		if kind == "echo" {
			fmt.Fprintf(&w, "%s %d %q", r.Header("Content-Encoding"), len(r.Body), string(r.Body[:2].clone()))
			return Ok()
		}
		if kind == "unchanged" {
			w.WriteHeader(304)
			w.SetHeader("Content-Type", r.QueryParam("type").or("text/plain"))
			return Ok()
		}
		if kind == "pieces" {
			for i := range 3 {
				fmt.Fprintf(&w, "%s piece %d\n", r.Query, i)
				w.Flush()?
			}
			return Ok()
		}
		if kind == "bodiless" {
			w.WriteHeader(204 + 100 * len(r.Query))
			w.Flush()?
			w.WriteString("never sent")
			w.Flush()?
			_ = w.Write([]byte(strings.Repeat("x", 100000)))?
			return Ok()
		}
		if kind == "untyped" {
			_ = w.Write([]byte(strings.Repeat("u", 200000)))?
			return Ok()
		}
		if kind == "large" {
			for _ := range 30 {
				w.WriteString(text())
			}
			_ = w.Write([]byte(strings.Repeat("x", 200000)))?
			w.WriteString("the end")
			return Ok()
		}
		if kind == "events" {
			w.SetHeader("Content-Type", "text/event-stream")
			for i := range 3 {
				fmt.Fprintf(&w, "event %d\n", i)
				w.Flush()?
				time.Sleep(300 * time.Millisecond)
			}
			return Ok()
		}
		w.WriteString(text())
		return Ok()
	})
	l := net.Listen("tcp", "127.0.0.1:0")?
	_ = os.Stderr.WriteString(l.Addr() + "\n")?
	return srv.Serve(l)
}
`)
	pid := 0 // of the server started last
	start := func(args ...string) string {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		t.Cleanup(cancel)
		cmd := exec.CommandContext(ctx, bin, args...)
		errs, err := cmd.StderrPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
		pid = cmd.Process.Pid
		addr, err := bufio.NewReader(errs).ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		return "http://" + strings.TrimSpace(addr)
	}
	// Without this the transport would ask for gzip and undo it by itself.
	client := &http.Client{Transport: &http.Transport{DisableCompression: true}, Timeout: 20 * time.Second}
	get := func(method, url, accept, body string) (*http.Response, []byte) {
		req, err := http.NewRequest(method, url, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if accept != "" {
			req.Header.Set("Accept-Encoding", accept)
		}
		if body != "" {
			req.Header.Set("Content-Encoding", "gzip")
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, url, err)
		}
		defer res.Body.Close()
		out, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatalf("%s %s: %v", method, url, err)
		}
		return res, out
	}
	text := strings.Repeat("some text to compress. ", 200)
	large := strings.Repeat(text, 30) + strings.Repeat("x", 200000) + "the end"

	off := start()
	for _, path := range []string{"/text", "/large"} {
		res, out := get("GET", off+path, "gzip", "")
		if res.Header.Get("Content-Encoding") != "" || res.Header.Get("Vary") != "" || (path == "/text" && string(out) != text) {
			t.Errorf("off %s: %v", path, res.Header)
		}
	}

	on := start("compress")
	for _, c := range []struct {
		path, accept   string
		packed, varies bool
	}{
		{"/text", "gzip", true, true},
		{"/text", "br, GZIP;q=0.5", true, true},
		{"/text", "*", true, true},
		{"/text", "", false, true},
		{"/text", "br", false, true},
		{"/text", "gzip;q=0", false, true},
		{"/text", "gzip; q=0.000, *", false, true},
		{"/json", "gzip", true, true},
		{"/weak", "gzip", true, true},
		{"/png", "gzip", false, false},
		{"/strong", "gzip", false, false},
		{"/range", "gzip", false, false},
		{"/keep", "gzip", false, false},
		{"/own", "gzip", false, false},
		{"/small", "gzip", false, true},
		{"/large", "gzip", true, true},
		{"/large", "", false, true},
	} {
		res, out := get("GET", on+c.path, c.accept, "")
		packed := res.Header.Get("Content-Encoding") == "gzip"
		varies := res.Header.Get("Vary") == "Accept-Encoding"
		if packed != c.packed || varies != c.varies {
			t.Errorf("%s %q: packed %v, Vary %v: %v", c.path, c.accept, packed, varies, res.Header)
			continue
		}
		want := text
		if c.path == "/large" {
			want = large
		} else if c.path == "/small" {
			want = "small"
		}
		got := string(out)
		if packed {
			got = gunzip(t, out)
			if res.ContentLength >= 0 && int(res.ContentLength) != len(out) {
				t.Errorf("%s: Content-Length %d for %d bytes", c.path, res.ContentLength, len(out))
			}
		}
		if got != want {
			t.Errorf("%s %q: %d bytes of body, want %d", c.path, c.accept, len(got), len(want))
		}
	}

	// HEAD says what GET would, and the connection stays in step.
	for range 2 {
		res, _ := get("HEAD", on+"/text", "gzip", "")
		if res.Header.Get("Content-Encoding") != "gzip" || res.ContentLength != -1 || res.Header.Get("Vary") == "" {
			t.Errorf("HEAD: %v %d", res.Header, res.ContentLength)
		}
		res, _ = get("HEAD", on+"/text", "", "")
		if res.Header.Get("Content-Encoding") != "" || res.ContentLength != int64(len(text)) {
			t.Errorf("HEAD without gzip: %v", res.Header)
		}
	}

	// A compressed request body is the handler's business.
	var packed bytes.Buffer
	z := gzip.NewWriter(&packed)
	z.Write([]byte("request"))
	z.Close()
	_, out := get("POST", on+"/echo", "", packed.String())
	if !strings.HasPrefix(string(out), "gzip ") || !strings.Contains(string(out), `"\x1f`) {
		t.Errorf("echo: %s", out)
	}

	// Each Flush arrives before the handler goes on.
	req, _ := http.NewRequest("GET", on+"/events", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	began := time.Now()
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	zr, err := gzip.NewReader(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(zr).ReadString('\n')
	if line != "event 0\n" || time.Since(began) > 500*time.Millisecond {
		t.Errorf("first event %q after %v, %v", line, time.Since(began), err)
	}

	// HTTP/1.0 has no chunks.
	conn, err := net.Dial("tcp", strings.TrimPrefix(on, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(20 * time.Second))
	io.WriteString(conn, "GET /large HTTP/1.0\r\nAccept-Encoding: gzip\r\n\r\n")
	old, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(old.Body)
	if err != nil || old.Header.Get("Content-Encoding") != "gzip" || gunzip(t, body) != large {
		t.Errorf("HTTP/1.0: %v %v", old.Header, err)
	}
	// HEAD after a Flush says what GET would: no length, and the same coding.
	for _, accept := range []string{"gzip", "identity"} {
		got, _ := get("GET", on+"/pieces", accept, "")
		head, _ := get("HEAD", on+"/pieces", accept, "")
		if head.Header.Get("Content-Length") != "" || head.Header.Get("Content-Encoding") != got.Header.Get("Content-Encoding") || head.Header.Get("Vary") != got.Header.Get("Vary") || got.Header.Get("Vary") != "Accept-Encoding" {
			t.Errorf("flushed, %s: GET %v, HEAD %v", accept, got.Header, head.Header)
		}
	}
	for path, vary := range map[string]string{"/unchanged": "Accept-Encoding", "/unchanged?type=image/png": ""} {
		res, out := get("GET", on+path, "gzip", "")
		if res.StatusCode != 304 || res.Header.Get("Vary") != vary || res.Header.Get("Content-Encoding") != "" || len(out) != 0 {
			t.Errorf("304 %s: %v", path, res.Header)
		}
	}
	// One connection's responses are compressed with the same memory.
	for i := range 5 {
		query := strings.Repeat(string(rune('a'+i)), 3+i)
		_, out := get("GET", on+"/pieces?"+query, "gzip", "")
		z, err := gzip.NewReader(bytes.NewReader(out))
		if err != nil {
			t.Fatal(err)
		}
		plain, err := io.ReadAll(z)
		if want := fmt.Sprintf("%[1]s piece 0\n%[1]s piece 1\n%[1]s piece 2\n", query); err != nil || string(plain) != want {
			t.Errorf("response %d: %q %v", i, plain, err)
		}
	}

	// Nothing follows the head of a 204 or 304, flushed or not: the next
	// response on the connection starts right there.
	for query, status := range map[string]string{"": "204", "x": "304"} {
		c, err := net.Dial("tcp", strings.TrimPrefix(on, "http://"))
		if err != nil {
			t.Fatal(err)
		}
		c.SetDeadline(time.Now().Add(20 * time.Second))
		fmt.Fprintf(c, "GET /bodiless?%s HTTP/1.1\r\nHost: x\r\n\r\nGET /small HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n", query)
		all, err := io.ReadAll(c)
		c.Close()
		first, rest, _ := strings.Cut(string(all), "\r\n\r\n")
		if err != nil || !strings.HasPrefix(first, "HTTP/1.1 "+status) || strings.Contains(first, "Transfer-Encoding") || strings.Contains(first, "Content-Length") || !strings.HasPrefix(rest, "HTTP/1.1 200") {
			t.Errorf("%s then another: %q %v", status, all, err)
		}
	}
	// A large untyped write is text to HEAD and GET alike.
	got, _ := get("GET", on+"/untyped", "gzip", "")
	head, _ := get("HEAD", on+"/untyped", "gzip", "")
	if got.Header.Get("Content-Encoding") != "gzip" || head.Header.Get("Content-Encoding") != "gzip" {
		t.Errorf("untyped: GET %v, HEAD %v", got.Header, head.Header)
	}
	// Idle connections hold no compressor and no large buffer.
	if _, err := os.Stat("/proc/self/status"); err == nil && os.Getenv("ALLOY_SANITIZE") == "" {
		rss := func() (kb int) {
			now, _ := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
			_, after, _ := strings.Cut(string(now), "VmRSS:")
			fmt.Sscan(after, &kb)
			return kb
		}
		before := rss()
		var clients []*http.Client
		for range 100 {
			client := &http.Client{Transport: &http.Transport{DisableCompression: true}, Timeout: 20 * time.Second}
			clients = append(clients, client)
			req, _ := http.NewRequest("GET", on+"/pieces?"+strings.Repeat("m", 10), nil)
			req.Header.Set("Accept-Encoding", "gzip")
			res, err := client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			io.Copy(io.Discard, res.Body)
			res.Body.Close()
		}
		if grown := rss() - before; grown > 20000 {
			t.Errorf("100 idle connections hold %d KB", grown)
		}
		for _, client := range clients {
			client.CloseIdleConnections()
		}
	}

}

// The client asks for gzip, decompresses it within MaxBodyBytes, and leaves it
// alone if the caller asked.
func TestHTTPClientGzip(t *testing.T) {
	pack := func(s string) []byte {
		var b bytes.Buffer
		z := gzip.NewWriter(&b)
		z.Write([]byte(s))
		z.Close()
		return b.Bytes()
	}
	text := strings.Repeat("0123456789", 1000)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		accept := r.Header.Get("Accept-Encoding")
		switch r.URL.Path {
		case "/asked":
			io.WriteString(w, accept+";")
		case "/text", "/chunked":
			w.Header().Set("Content-Encoding", "GZip")
			b := pack(text)
			if r.URL.Path == "/chunked" {
				w.Write(b[:10])
				w.(http.Flusher).Flush()
				b = b[10:]
			}
			w.Write(b)
		case "/bomb":
			w.Header().Set("Content-Encoding", "gzip")
			w.Write(pack(strings.Repeat("a", 1<<24)))
		case "/bad":
			w.Header().Set("Content-Encoding", "gzip")
			b := pack(text)
			w.Write(b[:len(b)-3])
		case "/empty":
			w.Header().Set("Content-Encoding", "gzip")
		case "/moved":
			w.Header().Set("Content-Encoding", "gzip")
			w.Header().Set("Location", "/asked")
			w.WriteHeader(302)
			io.WriteString(w, "not gzip")
		case "/flushed":
			// A flush after every byte: several times the size of the data.
			w.Header().Set("Content-Encoding", "gzip")
			z := gzip.NewWriter(w)
			for range 4000 {
				io.WriteString(z, "y")
				z.Flush()
			}
			z.Close()
		}
	}))
	defer server.Close()
	bin := buildAlloy(t, `package main

import (
	"fmt"
	"http"
	"os"
)

func show(c http.Client, r http.ClientRequest) {
	match c.Do(r) {
		Ok(res) => {
			text := res.Text()
			fmt.Printf("%d %q %q %q\n", len(res.Body), text[:min(20, len(text))], res.Header("Content-Encoding"), res.Header("Content-Length"))
		}
		Err(e) => fmt.Println(e)
	}
}

func main() {
	c := http.NewClient()
	c.MaxBodyBytes = 10000
	base := os.Args[1]
	for _, path := range []string{"/asked", "/text", "/chunked", "/bomb", "/bad", "/empty", "/asked"} {
		show(c, http.NewRequest("GET", base + path))
	}
	mine := http.NewRequest("GET", base + "/asked")
	mine.SetHeader("accept-encoding", "br")
	show(c, mine)
	part := http.NewRequest("GET", base + "/asked")
	part.SetHeader("Range", "bytes=0-1")
	show(c, part)
	raw := http.NewRequest("GET", base + "/text")
	raw.SetHeader("Accept-Encoding", "gzip")
	match c.Do(raw) {
		Ok(res) => fmt.Println(res.Body[0], res.Body[1], res.Header("Content-Encoding"))
		Err(e) => fmt.Println(e)
	}
	c.MaxBodyBytes = 9999
	show(c, http.NewRequest("GET", base + "/text"))
	show(c, http.NewRequest("GET", base + "/moved"))
	show(c, http.NewRequest("GET", base + "/flushed"))
	c.MaxRedirects = 0
	show(c, http.NewRequest("GET", base + "/moved"))
}
`)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, server.URL).CombinedOutput()
	want := `5 "gzip;" "" "5"
10000 "01234567890123456789" "" ""
10000 "01234567890123456789" "" ""
http: response body too large
http: gzip response body: gzip: unexpected end of input
0 "" "gzip" "0"
5 "gzip;" "" "5"
3 "br;" "" "3"
1 ";" "" "1"
31 139 GZip
http: response body too large
5 "gzip;" "" "5"
4000 "yyyyyyyyyyyyyyyyyyyy" "" ""
http: gzip response body: gzip: not a gzip header
`
	if err != nil || string(out) != want {
		t.Fatalf("%v\n%s\nwant\n%s", err, out, want)
	}
}
