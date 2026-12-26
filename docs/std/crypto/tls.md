---
title: "Package crypto/tls"
description: "Package tls: encrypted connections, TLS 1.2 and 1.3. A client checks the"
---

# Package crypto/tls

Package tls: encrypted connections, TLS 1.2 and 1.3. A client checks the
server's certificate against the system's roots and the server's name unless
told otherwise. As with net, a call that would block parks the task and can be
cancelled, and one task may read while another writes.

The work is done by the system's OpenSSL 3, which is loaded when a program
first uses this package. Without it, every function here returns an error that
says what to install.

## Constants

```
const VersionTLS12 = 0x0303
```

VersionTLS12 is TLS 1.2, the oldest that this package speaks.

```
const (
	VersionTLS13 = 0x0304
)
```

VersionTLS13 is TLS 1.3.

## Functions

```
func Client(raw own net.Conn, cfg Config) Result[Conn]
```

Client makes the client's end of an encrypted connection out of raw.
cfg.ServerName must be set, or InsecureSkipVerify. The handshake happens with
the first read or write, or in Handshake.

```
func Dial(network string, address string, cfg Config) Result[Conn]
```

Dial connects to "host:port" ("tcp") or a path ("unix") and does the
handshake. The certificate must be valid for the host, or cfg.ServerName.

Uses: net

```
func DialTimeout(network string, address string, cfg Config, d time.Duration) Result[Conn]
```

DialTimeout is Dial with a limit on all of it together.

Uses: net

```
func Listen(network string, address string, cfg Config) Result[Listener]
```

Listen accepts on "host:port" ("tcp"; ":0" picks a port) or a path ("unix").
cfg needs Certificates.

Uses: net

```
func LoadX509KeyPair(certFile string, keyFile string) Result[Certificate]
```

LoadX509KeyPair reads a certificate, followed by any intermediate ones, and
its private key from PEM files.

Uses: files

```
func NewCertPool() CertPool
```

NewCertPool is an empty pool, which trusts nobody.

```
func NewDialer(cfg Config) Result[Dialer]
```

NewDialer prepares a Config for connecting.

```
func NewListener(l own net.Listener, cfg Config) Result[Listener]
```

NewListener takes encrypted connections from l.

```
func Server(raw own net.Conn, cfg Config) Result[Conn]
```

Server makes the server's end of an encrypted connection out of raw. The
handshake happens with the first read or write, or in Handshake.

```
func SystemCertPool() CertPool
```

SystemCertPool has the system's roots, to add others to.

```
func VersionName(version int) string
```

VersionName gives "TLS 1.3" for VersionTLS13.

```
func X509KeyPair(certPEM []byte, keyPEM []byte) Result[Certificate]
```

X509KeyPair is LoadX509KeyPair for PEM data in memory.

## Types

### CertPool

```
type CertPool struct { /* unexported fields */ }
```

CertPool is a set of certificates to trust.

```
func (p mut CertPool) AppendCertsFromPEM(pem []byte) Result[void]
```

AppendCertsFromPEM adds the certificates in PEM data. Err if there are none or
one is malformed; the pool is then unchanged.

### Certificate

```
type Certificate struct { /* unexported fields */ }
```

Certificate is a certificate, those leading from it to a root, and its private
key. Copies made with clone share it.

### Config

```
type Config struct {
	RootCAs Option[CertPool]
	ServerName string
	Certificates []Certificate
	InsecureSkipVerify bool
	MinVersion int
	NextProtos []string
}
```

Config says how to make connections. Config{} is right for a client; a server
needs Certificates. Whether a certificate has been revoked is not checked.

```
func (c Config) Equal(o Config) bool
```

Equal reports whether both make the same connections. A certificate equals only
its clones.

### Conn

```
type Conn struct { /* unexported fields */ }
```

Conn is an encrypted connection. Its methods only borrow it, so one task may
read while another writes. An io.Reader and io.Writer. Dropping it tells the
other end that the data is complete, unless a write has failed; that waits at
most 5 seconds.

```
func (c mut Conn) Abort()
```

Abort closes the connection without telling the peer that the data is
complete, so that what it got counts as cut off.

```
func (c Conn) Alive() bool
```

Alive reports whether an idle connection can still be used: the peer has not
closed it, and there is nothing to read.

```
func (c mut Conn) Close()
```

Close closes the connection now rather than when c is dropped.

```
func (c Conn) CloseWrite() Result[void]
```

CloseWrite tells the peer no more is coming; reading still works.

```
func (c Conn) ConnectionState() ConnectionState
```

ConnectionState tells what the handshake agreed on.

```
func (c Conn) Fd() int32
```

Fd is the file descriptor, for std/http.

```
func (c Conn) Handshake() Result[void]
```

Handshake agrees on keys and, for a client, checks the server's certificate.
Reads and writes do it by themselves. After a timeout it can go on.

```
func (c Conn) LocalAddr() string
```

LocalAddr is the address of this end.

```
func (c Conn) Read(buf mut []byte) Result[int]
```

Read gives what has arrived, up to len(buf) bytes. 0 means the peer has said
that no more is coming. A connection that ends without that is an error:
somebody may have cut it.

```
func (c Conn) RemoteAddr() string
```

RemoteAddr is the address of the other end.

```
func (c mut Conn) SetReadTimeout(d time.Duration)
```

SetReadTimeout gives reads and Handshake d from now to finish. 0 removes the
limit.

```
func (c mut Conn) SetTimeout(d time.Duration)
```

SetTimeout gives reads and writes d from now to finish. 0 removes the limit.

```
func (c mut Conn) SetWriteTimeout(d time.Duration)
```

SetWriteTimeout gives writes d from now to finish. 0 removes the limit.

```
func (c Conn) Write(data []byte) Result[int]
```

Write sends all of data. Writes of several tasks may mix.

```
func (c Conn) WriteBoth(a []byte, b []byte) Result[int]
```

WriteBoth sends a then b, together where it can.

```
func (c Conn) WriteString(s string) Result[int]
```

WriteString sends all of s. It blocks, and returns Err on failure or when
the write timeout passes.

### ConnectionState

```
type ConnectionState struct {
	Version int
	CipherSuite string
	NegotiatedProtocol string
	ServerName string
}
```

ConnectionState describes a connection after its handshake.

### Dialer

```
type Dialer struct { /* unexported fields */ }
```

Dialer makes client connections with one Config, which it reads only once:
cheaper than Dial for many. Tasks can share it, and clone gives another
handle.

```
func (r Dialer) Dial(network string, address string, d time.Duration) Result[Conn]
```

Dial connects and does the handshake, within d if that is above 0.

Uses: net

### Listener

```
type Listener struct { /* unexported fields */ }
```

Listener takes incoming encrypted connections. Dropping it closes it.

```
func (l Listener) Accept() Result[Conn]
```

Accept blocks until a connection arrives. It doesn't wait for the handshake,
which is part of the connection's first read or write, so that a slow client
holds up nobody else.

```
func (l Listener) Addr() string
```

Addr is the address listened on, with the port that was picked.

```
func (l mut Listener) Close()
```

Close closes the listener now.

Uses: nothing

```
func (l mut Listener) SetTimeout(d time.Duration)
```

SetTimeout limits how long Accept calls wait, from now.

```
func (l Listener) Shutdown()
```

Shutdown makes Accept fail, including one another task is in.
