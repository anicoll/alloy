---
title: "Package net"
description: "Package net: TCP, UDP and Unix sockets. A call that would block parks the"
---

# Package net

Package net: TCP, UDP and Unix sockets. A call that would block parks the
task, not the thread, and returns early with an error if the task's scope is
cancelled. Sockets close when dropped. Package crypto/tls encrypts connections.

## Functions

```
func Dial(network string, address string) Result[Conn]
```

Dial connects to "host:port" ("tcp", "udp") or a path ("unix").

Uses: net

```
func DialTimeout(network string, address string, d time.Duration) Result[Conn]
```

DialTimeout is Dial with a limit on the lookup and the connect together.

Uses: net

```
func IsCancelled(e error) bool
```

IsCancelled reports whether the task's scope was cancelled.

```
func IsTimeout(e error) bool
```

IsTimeout reports whether an error came from a deadline passing.

```
func Listen(network string, address string) Result[Listener]
```

Listen accepts on "host:port" ("tcp"; ":0" picks a port) or a path
("unix"), which is removed when the listener closes.

Uses: net

```
func ListenPacket(network string, address string) Result[PacketConn]
```

ListenPacket opens a UDP socket on "host:port".

Uses: net

```
func LookupHost(name string) Result[[]string]
```

LookupHost gives the IP addresses of a name.

Uses: net

## Types

### Closed

```
type Closed struct {}
```

Closed is the error of Accept after Shutdown.

```
func (c Closed) Error() string
```

Error is the text of the error.

```
func (c Closed) Kind() errors.Kind
```

Kind says what sort of failure it is, for errors.Is.

### Conn

```
type Conn struct { /* unexported fields */ }
```

Conn is a connected stream. Its methods only borrow it, so one task may
read while another writes. An io.Reader and io.Writer.

```
func (c mut Conn) Close()
```

Close closes the connection now rather than when c is dropped.

```
func (c Conn) CloseRead() Result[void]
```

CloseRead makes reads, including one another task is in, return 0.

```
func (c Conn) CloseWrite() Result[void]
```

CloseWrite tells the peer no more is coming; reading still works.

```
func (c Conn) Fd() int32
```

Fd is the file descriptor, for std/http.

```
func (c Conn) LocalAddr() string
```

LocalAddr is the address of this end.

```
func (c Conn) Read(buf mut []byte) Result[int]
```

Read gives what has arrived, up to len(buf) bytes. 0 means the peer closed
its side.

```
func (c Conn) RemoteAddr() string
```

RemoteAddr is the address of the other end.

```
func (c mut Conn) SetReadTimeout(d time.Duration)
```

SetReadTimeout gives reads d from now to finish. 0 removes the limit.

```
func (c mut Conn) SetTimeout(d time.Duration)
```

SetTimeout gives reads and writes d from now to finish. 0 removes the limit.

```
func (c mut Conn) SetWriteTimeout(d time.Duration)
```

SetWriteTimeout gives writes d from now to finish. 0 removes the limit.

```
func (c Conn) Share() Conn
```

Share gives a second handle on the same connection, which stays open until
both are closed.

```
func (c Conn) Write(data []byte) Result[int]
```

Write sends all of data.

```
func (c Conn) WriteBoth(a []byte, b []byte) Result[int]
```

WriteBoth sends a then b with one system call where it can, so that a header
and a large body need not be joined first.

```
func (c Conn) WriteString(s string) Result[int]
```

WriteString sends all of s. It blocks, and returns Err on failure or when
the write timeout passes.

### Error

```
type Error struct {
	Op string
	Addr string
	// unexported fields
}
```

Error is a failure of a network call.

```
func (e Error) Error() string
```

Error is the text of the error.

```
func (e Error) Kind() errors.Kind
```

Kind says what sort of failure it is, for errors.Is.

### Listener

```
type Listener struct { /* unexported fields */ }
```

Listener takes incoming connections. Dropping it closes it.

```
func (l Listener) Accept() Result[Conn]
```

Accept blocks until a connection arrives. It returns Err after Shutdown or
when the time set by SetTimeout passes.

```
func (l Listener) Addr() string
```

Addr is the address listened on, with the port that was picked.

```
func (l mut Listener) Close()
```

Close closes the listener now, and removes the file of a unix one.

Uses: nothing

```
func (l mut Listener) SetTimeout(d time.Duration)
```

SetTimeout limits how long Accept calls wait, from now.

```
func (l Listener) Shutdown()
```

Shutdown makes Accept fail, including one another task is in, and refuses new
connections. The socket is closed when the listener is dropped. Ask for Addr
before: on macOS it is gone afterwards.

### PacketConn

```
type PacketConn struct { /* unexported fields */ }
```

PacketConn is a UDP socket. Dropping it closes it.

```
func (c PacketConn) Addr() string
```

Addr is the address listened on, with the port that was picked.

```
func (c PacketConn) ReadFrom(buf mut []byte) Result[(int, string)]
```

ReadFrom takes one datagram: its length (cut to len(buf)) and the sender.

```
func (c mut PacketConn) SetReadTimeout(d time.Duration)
```

SetReadTimeout gives ReadFrom d from now to finish. 0 removes the limit.

```
func (c PacketConn) WriteTo(data []byte, address string) Result[int]
```

WriteTo sends one datagram to "host:port".
