package tests

import (
	"bufio"
	"bytes"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// authority signs certificates for the tests.
type authority struct {
	dir  string
	cert *x509.Certificate
	key  crypto.Signer
	n    int64
}

func writePEM(t *testing.T, file, kind string, ders ...[]byte) string {
	t.Helper()
	var b []byte
	for _, d := range ders {
		b = append(b, pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: d})...)
	}
	if err := os.WriteFile(file, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

func newAuthority(t *testing.T, name string, parent *authority) *authority {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	a := &authority{dir: t.TempDir(), key: key, n: 100}
	c := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: name},
		NotBefore: time.Now().Add(-48 * time.Hour), NotAfter: time.Now().Add(48 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	signer, by := c, crypto.Signer(key)
	if parent != nil {
		signer, by = parent.cert, parent.key
	}
	der, err := x509.CreateCertificate(rand.Reader, c, signer, key.Public(), by)
	if err != nil {
		t.Fatal(err)
	}
	if a.cert, err = x509.ParseCertificate(der); err != nil {
		t.Fatal(err)
	}
	writePEM(t, a.file(), "CERTIFICATE", der)
	return a
}

func (a *authority) file() string { return filepath.Join(a.dir, "ca.pem") }

// issue makes a certificate for localhost, changed by edit, with its key.
func (a *authority) issue(t *testing.T, key crypto.Signer, edit func(*x509.Certificate)) (cert, keyFile string) {
	t.Helper()
	a.n++
	c := &x509.Certificate{
		SerialNumber: big.NewInt(a.n), Subject: pkix.Name{CommonName: "leaf"},
		NotBefore: time.Now().Add(-24 * time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
		DNSNames: []string{"localhost", "*.wild.test"}, IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)},
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	if edit != nil {
		edit(c)
	}
	if key == nil {
		k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		key = k
	}
	der, err := x509.CreateCertificate(rand.Reader, c, a.cert, key.Public(), a.key)
	if err != nil {
		t.Fatal(err)
	}
	kd, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(a.dir, fmt.Sprint(a.n))
	return writePEM(t, base+".crt", "CERTIFICATE", der, a.cert.Raw), writePEM(t, base+".key", "PRIVATE KEY", kd)
}

func (a *authority) pair(t *testing.T, key crypto.Signer, edit func(*x509.Certificate)) tls.Certificate {
	t.Helper()
	cert, k := a.issue(t, key, edit)
	c, err := tls.LoadX509KeyPair(cert, k)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func (a *authority) pool() *x509.CertPool {
	p := x509.NewCertPool()
	p.AddCert(a.cert)
	return p
}

var tlsPeerBin []byte // the built peer, for all tests

// tlsPeer builds tests/tls/peer.alloy, or skips the test if there is no OpenSSL.
func tlsPeer(t *testing.T, ca *authority) string {
	t.Helper()
	src, err := os.ReadFile("tls/peer.alloy")
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv("ALLOY_SANITIZE") == "thread" {
		// OpenSSL isn't built for the thread sanitizer, which would take what it
		// guards with atomics for races.
		f := filepath.Join(t.TempDir(), "suppressions")
		if err := os.WriteFile(f, []byte("called_from_lib:libssl.so.3\ncalled_from_lib:libcrypto.so.3\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("TSAN_OPTIONS", "suppressions="+f)
	}
	if tlsPeerBin == nil {
		b, err := os.ReadFile(buildAlloy(t, string(src)))
		if err != nil {
			t.Fatal(err)
		}
		tlsPeerBin = b
	}
	bin := filepath.Join(ca.dir, "peer")
	if err := os.WriteFile(bin, tlsPeerBin, 0o700); err != nil {
		t.Fatal(err)
	}
	cert, key := ca.issue(t, nil, nil)
	if out := peer(t, bin, "pair", cert, key); strings.Contains(out, "OpenSSL 3 is needed") {
		t.Skip(out)
	} else if out != "ok\n" {
		t.Fatal(out)
	}
	return bin
}

func peer(t *testing.T, bin string, args ...string) string {
	t.Helper()
	stdout, stderr, code := command(".", "", 60*time.Second, bin, args...)
	if code != 0 || stderr != "" {
		t.Errorf("%v: exit %d\n%s%s", args, code, stdout, stderr)
	}
	return stdout
}

// goServer runs serve for each raw connection.
func goServer(t *testing.T, serve func(net.Conn)) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				serve(c)
			}()
		}
	}()
	return l.Addr().String()
}

func echoTLS(cfg *tls.Config) func(net.Conn) {
	return func(raw net.Conn) {
		c := tls.Server(raw, cfg)
		if _, err := io.Copy(c, c); err == nil {
			c.Close()
		}
	}
}

func TestTLSClientVerifies(t *testing.T) {
	ca, other := newAuthority(t, "tests", nil), newAuthority(t, "others", nil)
	bin := tlsPeer(t, ca)
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	middle := newAuthority(t, "middle", ca)
	good := ca.pair(t, nil, nil)
	only := func(c tls.Certificate) *tls.Config { return &tls.Config{Certificates: []tls.Certificate{c}} }
	leafOnly := middle.pair(t, nil, nil)
	leafOnly.Certificate = leafOnly.Certificate[:1]
	selfFile := filepath.Join(ca.dir, "self.pem")
	selfSigned := func() tls.Certificate {
		k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		c := &x509.Certificate{SerialNumber: big.NewInt(9), NotAfter: time.Now().Add(time.Hour), DNSNames: []string{"localhost"}}
		der, err := x509.CreateCertificate(rand.Reader, c, c, k.Public(), k)
		if err != nil {
			t.Fatal(err)
		}
		writePEM(t, selfFile, "CERTIFICATE", der)
		return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: k}
	}()
	for _, c := range []struct {
		what        string
		cfg         *tls.Config
		mode        string
		roots, name string
		want        string
	}{
		{"1.3", only(good), "hello", ca.file(), "localhost", "TLS 1.3 "},
		{"address", only(good), "hello", ca.file(), "-", "TLS 1.3 "},
		{"IP as name", only(good), "hello", ca.file(), "127.0.0.1", "ping\nread 5\nok"},
		{"case and final dot", only(good), "hello", ca.file(), "LocalHost.", "ping\nread 5\nok"},
		{"wildcard", only(good), "hello", ca.file(), "a.wild.test", "read 5\nok"},
		{"RSA", only(ca.pair(t, rsaKey, nil)), "hello", ca.file(), "localhost", "read 5\nok"},
		{"1.2", &tls.Config{Certificates: []tls.Certificate{good}, MaxVersion: tls.VersionTLS12}, "hello", ca.file(), "localhost", "TLS 1.2 TLS_ECDHE_ECDSA_WITH_"},
		{"1.2 RSA", &tls.Config{Certificates: []tls.Certificate{ca.pair(t, rsaKey, nil)}, MaxVersion: tls.VersionTLS12}, "hello", ca.file(), "localhost", "TLS 1.2 TLS_ECDHE_RSA_WITH_"},
		{"ALPN", &tls.Config{Certificates: []tls.Certificate{good}, NextProtos: []string{"z"}}, "hello13", ca.file(), "localhost", "alpn=z"},
		{"trusted intermediate", only(leafOnly), "hello", middle.file(), "localhost", "read 5\nok"},
		{"trusted itself", only(selfSigned), "hello", selfFile, "localhost", "read 5\nok"},
		{"insecure", only(other.pair(t, nil, nil)), "hello", "insecure", "wrong.test", "read 5\nok"},

		{"wrong name", only(good), "hello", ca.file(), "wrong.test", "error: tls: handshake: the certificate is not valid for wrong.test"},
		{"wrong IP", only(good), "hello", ca.file(), "127.0.0.2", "error: tls: handshake: the certificate is not valid for 127.0.0.2"},
		{"wildcard two deep", only(good), "hello", ca.file(), "a.b.wild.test", "not valid for a.b.wild.test"},
		{"wildcard itself", only(good), "hello", ca.file(), "wild.test", "not valid for wild.test"},
		{"name as pattern", only(good), "hello", ca.file(), "*.wild.test", "bad server name"},
		{"name as suffix", only(good), "hello", ca.file(), ".wild.test", "bad server name"},
		{"common name only", only(ca.pair(t, nil, func(c *x509.Certificate) {
			c.DNSNames, c.IPAddresses, c.Subject.CommonName = nil, nil, "localhost"
		})), "hello", ca.file(), "localhost", "not valid for localhost"},
		{"expired", only(ca.pair(t, nil, func(c *x509.Certificate) { c.NotAfter = time.Now().Add(-time.Hour) })), "hello", ca.file(), "localhost", "the certificate has expired"},
		{"too early", only(ca.pair(t, nil, func(c *x509.Certificate) { c.NotBefore = time.Now().Add(time.Hour) })), "hello", ca.file(), "localhost", "the certificate is not valid yet"},
		{"for clients", only(ca.pair(t, nil, func(c *x509.Certificate) { c.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth} })), "hello", ca.file(), "localhost", "the certificate was refused: "},
		{"unknown authority", only(other.pair(t, nil, nil)), "hello", ca.file(), "localhost", "signed by an unknown authority"},
		{"empty pool", only(good), "hello", "none", "localhost", "signed by an unknown authority"},
		{"system's roots", only(good), "hello", "system", "localhost", "signed by an unknown authority"},
		{"self-signed", only(selfSigned), "hello", ca.file(), "localhost", "signed by an unknown authority"},
		{"no intermediate", only(leafOnly), "hello", ca.file(), "localhost", "signed by an unknown authority"},
		{"1.1", &tls.Config{Certificates: []tls.Certificate{good}, MinVersion: tls.VersionTLS10, MaxVersion: tls.VersionTLS11}, "hello", "insecure", "localhost", "error: tls: handshake: the other end refused: "},
		{"1.2 when 1.3 is asked", &tls.Config{Certificates: []tls.Certificate{good}, MaxVersion: tls.VersionTLS12}, "hello13", ca.file(), "localhost", "error: tls: handshake: the other end refused: "},
	} {
		t.Run(c.what, func(t *testing.T) {
			got := peer(t, bin, c.mode, goServer(t, echoTLS(c.cfg)), c.roots, c.name)
			if !strings.Contains(got, c.want) || strings.Contains(c.want, "ok") != strings.HasSuffix(got, "\nok\n") && !strings.HasPrefix(c.want, "TLS") && !strings.HasPrefix(c.want, "alpn") {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

// How connections end, by a server that is not well.
func TestTLSClientEnds(t *testing.T) {
	ca := newAuthority(t, "tests", nil)
	bin := tlsPeer(t, ca)
	cfg := &tls.Config{Certificates: []tls.Certificate{ca.pair(t, nil, nil)}}
	cfg12 := cfg.Clone()
	cfg12.MaxVersion = tls.VersionTLS12
	partial := func(cfg *tls.Config, orderly bool) func(net.Conn) {
		return func(raw net.Conn) {
			c := tls.Server(raw, cfg)
			bufio.NewReader(c).ReadString('\n')
			c.Write(make([]byte, 50000))
			// Closing with something unread would reset the connection.
			io.Copy(io.Discard, c)
			if orderly {
				c.CloseWrite()
			}
		}
	}
	for _, c := range []struct {
		what  string
		serve func(net.Conn)
		want  string
	}{
		{"orderly", partial(cfg, true), "read 50000\nok\n"},
		{"orderly 1.2", partial(cfg12, true), "read 50000\nok\n"},
		{"cut", partial(cfg, false), "after 50000\nerror: tls: read: the connection was cut off: data may be missing\n"},
		{"cut 1.2", partial(cfg12, false), "after 50000\nerror: tls: read: the connection was cut off: data may be missing\n"},
		{"closed at once", func(net.Conn) {}, "error: tls: handshake: "},
		{"closed in the handshake", func(c net.Conn) {
			c.Read(make([]byte, 4096))
			c.(*net.TCPConn).CloseWrite()
			io.Copy(io.Discard, c)
		}, "error: tls: handshake: the connection was closed during the handshake\n"},
		{"closed in a record", func(c net.Conn) {
			c.Read(make([]byte, 4096))
			c.Write([]byte{22, 3, 3, 0, 100, 2, 0})
			c.(*net.TCPConn).CloseWrite()
			io.Copy(io.Discard, c)
		}, "error: tls: handshake: the connection was closed during the handshake\n"},
		{"no TLS", func(c net.Conn) {
			c.Read(make([]byte, 4096))
			io.WriteString(c, "HTTP/1.1 400 Bad Request\r\n\r\n")
			io.Copy(io.Discard, c)
		}, "is the other end speaking TLS?"},
		{"noise after the handshake", func(raw net.Conn) {
			c := tls.Server(raw, cfg)
			bufio.NewReader(c).ReadString('\n')
			raw.Write([]byte{23, 3, 3, 0, 30})
			raw.Write(make([]byte, 30))
			io.Copy(io.Discard, raw)
		}, "after 0\nerror: tls: read: decryption failed or bad record mac\n"},
	} {
		t.Run(c.what, func(t *testing.T) {
			got := peer(t, bin, "hello", goServer(t, c.serve), ca.file(), "localhost")
			if !strings.Contains(got, c.want) {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

// A blocked operation ends at its deadline and when its scope is cancelled.
func TestTLSStops(t *testing.T) {
	ca := newAuthority(t, "tests", nil)
	bin := tlsPeer(t, ca)
	cfg := &tls.Config{Certificates: []tls.Certificate{ca.pair(t, nil, nil)}}
	mute := goServer(t, func(c net.Conn) { io.Copy(io.Discard, c) })
	idle := goServer(t, func(raw net.Conn) { tls.Server(raw, cfg).Handshake(); time.Sleep(time.Minute) })
	cert, key := ca.issue(t, nil, nil)
	for _, how := range []string{"cancel", "timeout"} {
		for _, c := range [][]string{
			{"dial", mute, ca.file(), "localhost", "handshake"},
			{"read", idle, ca.file(), "localhost", "read"},
			{"write", idle, ca.file(), "localhost", "write"},
			{"accept", cert, "insecure", key, "handshake"},
		} {
			start := time.Now()
			got := peer(t, bin, "block", c[0], how, c[1], c[2], c[3])
			want := "timeout: tls: " + c[4] + ": i/o timeout\n"
			if how == "cancel" {
				want = "cancelled: tls: " + c[4] + ": operation cancelled\n"
			}
			if got != want || time.Since(start) > 10*time.Second {
				t.Errorf("%s %s: %q after %v, want %q", how, c[0], got, time.Since(start), want)
			}
		}
	}
}

func TestTLSTraffic(t *testing.T) {
	ca := newAuthority(t, "tests", nil)
	bin := tlsPeer(t, ca)
	cfg := &tls.Config{Certificates: []tls.Certificate{ca.pair(t, nil, nil)}}
	cfg12 := cfg.Clone()
	cfg12.MaxVersion = tls.VersionTLS12
	size, conns := "30000000", "200"
	if v := os.Getenv("ALLOY_SANITIZE"); v != "" && v != "0" {
		size, conns = "3000000", "40"
	}
	for name, c := range map[string]*tls.Config{"1.3": cfg, "1.2": cfg12} {
		t.Run(name, func(t *testing.T) {
			addr := goServer(t, echoTLS(c))
			if got := peer(t, bin, "many", addr, ca.file(), "localhost", "2", size); got != "ok\n" {
				t.Error(got)
			}
			if got := peer(t, bin, "many", addr, ca.file(), "localhost", conns, "100000"); got != "ok\n" {
				t.Error(got)
			}
			if got := peer(t, bin, "shared", addr, ca.file(), "localhost"); got != "2000000\nok\n" {
				t.Error(got)
			}
		})
	}
}

// A task writes, or closes, while a reader has only part of a message for OpenSSL
// itself: here a ticket of several records, which come one at a time.
func TestTLSWriteDuringTicket(t *testing.T) {
	ca := newAuthority(t, "tests", nil)
	bin := tlsPeer(t, ca)
	cfg := &tls.Config{Certificates: []tls.Certificate{ca.pair(t, nil, nil)}, MinVersion: tls.VersionTLS13}
	cfg.WrapSession = func(tls.ConnectionState, *tls.SessionState) ([]byte, error) { return make([]byte, 60000), nil }
	server := goServer(t, echoTLS(cfg))
	last := make(chan int, 1) // the length of the client's last record
	addr := goServer(t, func(c net.Conn) {
		s, err := net.Dial("tcp", server)
		if err != nil {
			return
		}
		defer s.Close()
		go func() {
			r, size := bufio.NewReader(c), 0
			for {
				head, err := r.Peek(5)
				if err != nil {
					break
				}
				size = int(head[3])<<8 + int(head[4])
				if _, err := io.CopyN(s, r, int64(5+size)); err != nil {
					break
				}
			}
			last <- size
			s.(*net.TCPConn).CloseWrite()
		}()
		r := bufio.NewReader(s)
		for n := 0; ; n++ {
			head, err := r.Peek(5)
			if err != nil {
				return
			}
			if n < 12 {
				time.Sleep(50 * time.Millisecond)
			}
			if _, err := io.CopyN(c, r, 5+int64(head[3])<<8+int64(head[4])); err != nil {
				return
			}
		}
	})
	for _, writes := range []int{500, 0} {
		if got, want := peer(t, bin, "chat", addr, ca.file(), "localhost", fmt.Sprint(writes)), fmt.Sprintf("back %d\nok\n", writes*10); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
		// An alert: 2 bytes, its kind and 16 for authentication. Go takes the end
		// of the connection for a goodbye too.
		if n := <-last; n != 19 {
			t.Errorf("%d writes: the last record has %d bytes: no goodbye", writes, n)
		}
	}
}

// running is an Alloy server that stops when its standard input closes.
type running struct {
	addr string
	in   io.Closer
	out  *bufio.Reader
	err  bytes.Buffer
	cmd  *exec.Cmd
}

func startPeer(t *testing.T, bin string, args ...string) *running {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	r := &running{cmd: exec.CommandContext(ctx, bin, args...)}
	in, err := r.cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	r.in = in
	pipe, err := r.cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	r.cmd.Stderr = &r.err
	if err := r.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	r.out = bufio.NewReader(pipe)
	line, err := r.out.ReadString('\n')
	if err != nil {
		t.Fatal(err, r.err.String())
	}
	r.addr = strings.TrimSpace(line)
	return r
}

func (r *running) stop(t *testing.T) (stdout, stderr string) {
	t.Helper()
	r.in.Close()
	b, _ := io.ReadAll(r.out)
	if err := r.cmd.Wait(); err != nil {
		t.Errorf("server: %v\n%s", err, r.err.String())
	}
	return string(b), r.err.String()
}

func TestTLSServer(t *testing.T) {
	ca := newAuthority(t, "tests", nil)
	bin := tlsPeer(t, ca)
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	named := func(names ...string) func(*x509.Certificate) {
		return func(c *x509.Certificate) { c.DNSNames = names }
	}
	c1, k1 := ca.issue(t, nil, named("one.test"))
	c2, k2 := ca.issue(t, nil, named("two.test"))
	c3, k3 := ca.issue(t, rsaKey, named("two.test"))
	s := startPeer(t, bin, "server", c1, k1, c2, k2, c3, k3)
	dial := func(cfg *tls.Config, name string) (*tls.Conn, error) {
		cfg.RootCAs, cfg.ServerName = ca.pool(), name
		return tls.DialWithDialer(&net.Dialer{Timeout: 20 * time.Second}, "tcp", s.addr, cfg)
	}
	ask := func(what string, cfg *tls.Config, name, proto, kind string) {
		t.Helper()
		c, err := dial(cfg, name)
		if err != nil {
			t.Errorf("%s: %v", what, err)
			return
		}
		defer c.Close()
		st := c.ConnectionState()
		if got := st.PeerCertificates[0].PublicKeyAlgorithm.String(); !strings.Contains(got, kind) || st.NegotiatedProtocol != proto {
			t.Errorf("%s: %s, protocol %q", what, got, st.NegotiatedProtocol)
		}
		data := make([]byte, 200000)
		rand.Read(data)
		go func() { c.Write(data); c.CloseWrite() }()
		if got, err := io.ReadAll(c); err != nil || !bytes.Equal(got, data) {
			t.Errorf("%s: %d bytes, %v", what, len(got), err)
		}
	}
	ask("first", &tls.Config{}, "one.test", "", "ECDSA")
	ask("second", &tls.Config{}, "two.test", "", "")
	ask("1.2", &tls.Config{MaxVersion: tls.VersionTLS12}, "two.test", "", "")
	ask("RSA of two", &tls.Config{MaxVersion: tls.VersionTLS12, CipherSuites: []uint16{tls.TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256}}, "two.test", "", "RSA")
	ask("ALPN", &tls.Config{NextProtos: []string{"a", "b"}}, "one.test", "b", "ECDSA")

	refused := func(what string, cfg *tls.Config, name, want string) {
		t.Helper()
		c, err := dial(cfg, name)
		if err == nil { // the alert may come after the client is done
			_, err = c.Read(make([]byte, 1))
			c.Close()
		}
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", what, err, want)
		}
	}
	refused("no such name", &tls.Config{}, "three.test", "not three.test")
	refused("old", &tls.Config{MinVersion: tls.VersionTLS10, MaxVersion: tls.VersionTLS11}, "one.test", "protocol version not supported")
	refused("ALPN", &tls.Config{NextProtos: []string{"h2"}}, "one.test", "no application protocol")
	refused("without forward secrecy", &tls.Config{MaxVersion: tls.VersionTLS12, CipherSuites: []uint16{tls.TLS_RSA_WITH_AES_128_GCM_SHA256}}, "one.test", "handshake failure")

	// Abort is seen as a cut. (Go's client reports it as a normal end.)
	if got := peer(t, bin, "say", s.addr, ca.file(), "one.test", "abort"); !strings.HasSuffix(got, "after 0\nerror: tls: read: the connection was cut off: data may be missing\n") {
		t.Errorf("abort: %q", got)
	}
	// The client is cut off.
	if c, err := dial(&tls.Config{}, "one.test"); err != nil {
		t.Error(err)
	} else {
		c.NetConn().Close()
	}
	// Not TLS, and nothing at all.
	if c, err := net.Dial("tcp", s.addr); err != nil {
		t.Error(err)
	} else {
		io.WriteString(c, "GET / HTTP/1.0\r\n\r\n")
		io.Copy(io.Discard, c)
		c.Close()
	}
	if c, err := net.Dial("tcp", s.addr); err == nil {
		c.Close()
	}
	time.Sleep(200 * time.Millisecond)
	out, stderr := s.stop(t)
	for _, want := range []string{
		"TLS 1.3 sni=one.test alpn=\n", "TLS 1.2 sni=two.test alpn=\n", "TLS 1.3 sni=one.test alpn=b\n",
		"handshake: tls: handshake: the other end refused: ", // bad certificate
		"handshake: tls: handshake: unsupported protocol\n",
		"handshake: tls: handshake: no shared cipher\n",
		"read: tls: read: the connection was cut off: data may be missing\n",
		"handshake: tls: handshake: http request (is the other end speaking TLS?)\n",
		"handshake: tls: handshake: the connection was closed during the handshake\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s%s", want, out, stderr)
		}
	}
}

// The server asks for another key share, and so for its certificate twice.
func TestTLSCertificateAfterRetry(t *testing.T) {
	ca := newAuthority(t, "tests", nil)
	bin := tlsPeer(t, ca)
	conf := filepath.Join(ca.dir, "openssl.cnf")
	if err := os.WriteFile(conf, []byte("openssl_conf = a\n[a]\nssl_conf = b\n[b]\nsystem_default = c\n[c]\nGroups = X25519\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OPENSSL_CONF", conf)
	var files []string
	for _, name := range []string{"one.test", "two.test"} {
		c, k := ca.issue(t, nil, func(c *x509.Certificate) { c.DNSNames = []string{name} })
		files = append(files, c, k)
	}
	s := startPeer(t, bin, append([]string{"server"}, files...)...)
	c, err := tls.Dial("tcp", s.addr, &tls.Config{RootCAs: ca.pool(), ServerName: "two.test", CurvePreferences: []tls.CurveID{tls.X25519, tls.CurveP384}})
	if err != nil {
		t.Error(err)
	} else {
		if !c.ConnectionState().HelloRetryRequest {
			t.Error("no second hello")
		}
		c.CloseWrite()
		io.ReadAll(c)
		c.Close()
	}
	s.stop(t)
}

func TestHTTPSServer(t *testing.T) {
	ca := newAuthority(t, "tests", nil)
	bin := tlsPeer(t, ca)
	cert, key := ca.issue(t, nil, nil)
	s := startPeer(t, bin, "web", cert, key)
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: ca.pool(), NextProtos: []string{"http/1.1"}}}, Timeout: 30 * time.Second}
	body := make([]byte, 3000000)
	rand.Read(body)
	for range 3 {
		r, err := client.Post("https://"+s.addr+"/echo", "x/y", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if got, err := io.ReadAll(r.Body); err != nil || !bytes.Equal(got, body) || r.TLS.Version != tls.VersionTLS13 || r.TLS.NegotiatedProtocol != "http/1.1" {
			t.Errorf("echo: %d bytes, %v", len(got), err)
		}
		r.Body.Close()
	}
	r, err := client.Get("https://" + s.addr + "/big")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := io.ReadAll(r.Body); err != nil || len(got) != 3000000 {
		t.Errorf("big: %d bytes, %v", len(got), err)
	}
	r.Body.Close()

	// HTTP/1.0 has only the end of the connection to end a body with, so only
	// TLS can tell that this one is incomplete.
	if got := peer(t, bin, "say", s.addr, ca.file(), "-", "GET /half HTTP/1.0\r\n\r\n"); !strings.HasSuffix(got, "error: tls: read: the connection was cut off: data may be missing\n") {
		t.Errorf("half: %q", got)
	}

	// A client that never speaks is dropped; one that speaks HTTP is told off.
	raw, err := net.Dial("tcp", s.addr)
	if err != nil {
		t.Fatal(err)
	}
	raw.SetDeadline(time.Now().Add(20 * time.Second))
	if _, err := io.ReadAll(raw); err != nil && os.IsTimeout(err) {
		t.Error("a silent client is kept")
	}
	raw.Close()

	// Stopping ends the idle connection and one in its handshake.
	raw, err = net.Dial("tcp", s.addr)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	time.Sleep(100 * time.Millisecond)
	start := time.Now()
	out, _ := s.stop(t)
	if out != "stopped\nok\n" || time.Since(start) > 1500*time.Millisecond {
		t.Errorf("%q after %v", out, time.Since(start))
	}
}

func TestHTTPSClient(t *testing.T) {
	ca := newAuthority(t, "tests", nil)
	bin := tlsPeer(t, ca)
	var conns atomic.Int32
	plain := goServer(t, func(c net.Conn) {
		r, err := http.ReadRequest(bufio.NewReader(c))
		if err == nil {
			fmt.Fprintf(c, "HTTP/1.1 200 OK\r\nConnection: close\r\n\r\nplain, auth %q", r.Header.Get("Authorization"))
		}
	})
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "%s auth %q", r.URL.Path, r.Header.Get("Authorization"))
	})
	mux.HandleFunc("/down", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "http://"+plain+"/", 302) })
	mux.HandleFunc("/moved", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/there", 302) })
	raw := func(answer string, orderly bool) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			c, _, err := w.(http.Hijacker).Hijack()
			if err != nil {
				return
			}
			io.WriteString(c, answer)
			if orderly {
				c.Close()
			} else {
				c.(*tls.Conn).NetConn().Close()
			}
		}
	}
	mux.HandleFunc("/until-end", raw("HTTP/1.1 200 OK\r\n\r\nall of it", true))
	mux.HandleFunc("/cut", raw("HTTP/1.1 200 OK\r\n\r\nhalf of", false))
	mux.HandleFunc("/short", raw("HTTP/1.1 200 OK\r\nContent-Length: 100\r\n\r\nhalf of", true))
	srv := &http.Server{
		Handler:   mux,
		TLSConfig: &tls.Config{Certificates: []tls.Certificate{ca.pair(t, nil, nil)}},
		ErrorLog:  log.New(io.Discard, "", 0),
		ConnState: func(_ net.Conn, s http.ConnState) {
			if s == http.StateNew {
				conns.Add(1)
			}
		},
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go srv.ServeTLS(l, "", "")
	defer srv.Close()
	base := "https://" + l.Addr().String()
	got := peer(t, bin, "fetch", ca.file(), base+"/a", base+"/b", base+"/moved")
	if want := "200 16 /a auth \"secret\"\n200 16 /b auth \"secret\"\n200 20 /there auth \"secret\"\nok\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if n := conns.Load(); n != 1 {
		t.Errorf("%d connections", n)
	}
	for path, want := range map[string]string{
		"/down":      "200 14 plain, auth \"\"\n",
		"/until-end": "200 9 all of it\n",
		"/cut":       "error: tls: read: the connection was cut off: data may be missing\n",
		"/short":     "error: http: the body was cut short\n",
	} {
		if got := peer(t, bin, "fetch", ca.file(), base+path); got != want+"ok\n" {
			t.Errorf("%s: got %q, want %q", path, got, want)
		}
	}
	if got := peer(t, bin, "fetch", "system", base+"/a"); !strings.Contains(got, "signed by an unknown authority") {
		t.Errorf("system's roots: %q", got)
	}
	port := l.Addr().(*net.TCPAddr).Port
	local := fmt.Sprintf("https://localhost:%d", port)
	mux.HandleFunc("/show", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		fmt.Fprintf(w, "auth %q cookie %q other %q body %q", r.Header.Get("Authorization"), r.Header.Get("Cookie"), r.Header.Get("X-Other"), b)
	})
	for path, to := range map[string]string{"/same": "/show", "/away": local + "/show", "/round": local + "/back", "/back": base + "/show", "/plain": "http://" + plain + "/"} {
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, to, 307) })
	}
	for path, want := range map[string]string{
		"/same":  "auth \"secret\" cookie \"a=1\" other \"kept\" body \"card\"\nok\n",
		"/away":  "auth \"\" cookie \"\" other \"kept\" body \"card\"\nok\n",
		"/round": "auth \"\" cookie \"\" other \"kept\" body \"card\"\nok\n",
		"/plain": "error: http: not sending the body on to \"http://" + plain + "/\": the redirect leaves https\n",
	} {
		if got := peer(t, bin, "post", ca.file(), base+path); got != want {
			t.Errorf("%s: got %q, want %q", path, got, want)
		}
	}
	if got := peer(t, bin, "change", ca.file(), base+"/a"); got != "200\ntrue\n200 200\nok\n" {
		t.Errorf("changing Client.TLS: %q", got)
	}
	if got := peer(t, bin, "fetch", ca.file(), fmt.Sprintf("https://127.0.0.2:%d/", port)); strings.HasPrefix(got, "200") {
		t.Errorf("another host: %q", got)
	}
}

func TestTLSFiles(t *testing.T) {
	ca := newAuthority(t, "tests", nil)
	bin := tlsPeer(t, ca)
	cert, key := ca.issue(t, nil, nil)
	_, otherKey := ca.issue(t, nil, nil)
	junk := filepath.Join(ca.dir, "junk")
	if err := os.WriteFile(junk, []byte("-----BEGIN CERTIFICATE-----\nMIIB\n-----END CERTIFICATE-----\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ec, err := x509.MarshalECPrivateKey(ca.key.(*ecdsa.PrivateKey))
	if err != nil {
		t.Fatal(err)
	}
	block, err := x509.EncryptPEMBlock(rand.Reader, "EC PRIVATE KEY", ec, []byte("x"), x509.PEMCipherAES128)
	if err != nil {
		t.Fatal(err)
	}
	locked := filepath.Join(ca.dir, "locked")
	if err := os.WriteFile(locked, pem.EncodeToMemory(block), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range [][3]string{
		{cert, otherKey, "error: tls: load key pair: the private key does not belong to the certificate\n"},
		{cert, cert, "error: tls: load key pair: no usable private key in the PEM data ("},
		{key, key, "error: tls: load key pair: no certificate in the PEM data\n"},
		{junk, key, "error: tls: load key pair: "},
		{cert, locked, "error: tls: load key pair: the private key is encrypted, which isn't supported\n"},
		{cert, ca.dir + "/none", "/none: No such file or directory\n"},
		{ca.dir, key, "Invalid argument\n"},
	} {
		if got := peer(t, bin, "pair", c[0], c[1]); !strings.Contains(got, c[2]) {
			t.Errorf("%v: got %q", c, got)
		}
	}
	for _, c := range [][2]string{{"", "no certificate"}, {"hello", "no certificate"}} {
		if got := peer(t, bin, "pool", c[0]); !strings.Contains(got, c[1]) {
			t.Errorf("pool %q: %q", c[0], got)
		}
	}
	if runtime.GOOS != "linux" {
		return
	}
	// Without a usable library the program goes on, with an error.
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "libssl.so.3"), []byte("not a library"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LD_LIBRARY_PATH", dir)
	if got := peer(t, bin, "pair", cert, key); !strings.HasPrefix(got, "error: tls: load key pair: OpenSSL 3 is needed and could not be loaded (install") {
		t.Errorf("without the library: %q", got)
	}
}
