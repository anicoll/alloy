package mod

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func moduleZip(t *testing.T, path string) []byte {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	w, err := z.Create(FileName)
	if err != nil {
		t.Fatal(err)
	}
	io.WriteString(w, "module "+path+"\n")
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// An https mirror must not lead to a host or scheme that others can change on
// the way: the first download of a module is compared with nothing.
func TestMirrorRedirects(t *testing.T) {
	data := moduleZip(t, "github.com/bob/tables")
	hits := 0
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		w.Write(data)
	}))
	defer plain.Close()
	to := ""
	secure := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/zip"):
			w.Write(data)
		case strings.HasPrefix(r.URL.Path, "/hop"):
			http.Redirect(w, r, plain.URL, http.StatusFound)
		default:
			http.Redirect(w, r, to, http.StatusFound)
		}
	}))
	defer secure.Close()
	old := mirrorClient.Transport
	mirrorClient.Transport = secure.Client().Transport
	defer func() { mirrorClient.Transport = old }()

	for _, c := range []struct{ from, to, err string }{
		{secure.URL, secure.URL + "/zip", ""},
		{secure.URL, plain.URL, "not https"},
		{secure.URL, secure.URL + "/hop", "not https"},
		{secure.URL, "http://mirror.invalid/x", "not https"},
		{secure.URL, "ftp://mirror.invalid/x", "not https"},
		{secure.URL, secure.URL, "10 redirects"},
		{plain.URL, "", ""},
	} {
		to = c.to
		t.Setenv("ALLOY_MIRROR", c.from)
		g, err := newFetcher(io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		before := hits
		_, err = g.fromMirror(g.mirror, "github.com/bob/tables", "v1.0.0")
		g.close()
		if c.err == "" && err != nil || c.err != "" && (err == nil || !strings.Contains(err.Error(), c.err)) {
			t.Errorf("%s to %s: %v, want %q", c.from, c.to, err, c.err)
		}
		if c.err != "" && hits != before {
			t.Errorf("%s to %s: plain http was asked", c.from, c.to)
		}
	}
}

func TestMirrorSetting(t *testing.T) {
	for _, v := range []string{
		"https://bob:hunter2@example.com", "https://hunter2@example.com", "https://bob:hunter2@example.com:x",
		"bob:hunter2@example.com", "https://example.com?token=hunter2", "https://example.com#hunter2",
		"http://example.com/hunter2", "hunter2", "https://:443/hunter2", "https://bob:%zzhunter2@example.com",
	} {
		t.Setenv("ALLOY_MIRROR", v)
		_, err := newFetcher(io.Discard)
		if err == nil || !strings.HasPrefix(err.Error(), "ALLOY_MIRROR ") {
			t.Errorf("%s: %v, want an error", v, err)
		} else if strings.Contains(err.Error(), "hunter2") {
			t.Errorf("the error shows the value: %v", err)
		}
	}
}

// A mirror that hangs, before its answer or in the middle, or that is broken
// costs a warning and a little time, not the module.
func TestMirrorTrouble(t *testing.T) {
	testRepo(t)
	oldTime := mirrorTime
	mirrorTime = 200 * time.Millisecond
	defer func() { mirrorTime = oldTime }()
	done := make(chan struct{})
	for name, c := range map[string]struct {
		answer http.HandlerFunc
		log    string
		asked  int
	}{
		"hang": {func(_ http.ResponseWriter, r *http.Request) { <-done }, "sent less than", 1},
		"stall": {func(w http.ResponseWriter, r *http.Request) {
			w.Write(make([]byte, 10))
			w.(http.Flusher).Flush()
			<-done
		}, "sent less than", 1},
		"broken":  {func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) }, "500", 2},
		"missing": {http.NotFound, "", 2},
	} {
		t.Run(name, func(t *testing.T) {
			asked := 0
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { asked++; c.answer(w, r) }))
			defer s.CloseClientConnections()
			t.Setenv("ALLOY_MIRROR", s.URL)
			var log bytes.Buffer
			g, err := newFetcher(&log)
			if err != nil {
				t.Fatal(err)
			}
			defer g.close()
			for range 2 {
				if _, err := g.get("github.com/bob/tables", "v1.0.0"); err != nil {
					t.Error(err)
				}
			}
			if asked != c.asked {
				t.Errorf("asked %d times, want %d", asked, c.asked)
			}
			if c.log == "" && log.Len() > 0 || !strings.Contains(log.String(), c.log) || c.log != "" && !strings.Contains(log.String(), s.URL) {
				t.Errorf("log %q, want %q", log.String(), c.log)
			}
		})
	}
	close(done)
}
