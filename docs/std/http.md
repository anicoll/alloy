---
title: "Package http"
description: "Package http: a server and client for HTTP/1.1 on std net, and with"
---

# Package http

Package http: a server and client for HTTP/1.1 on std net, and with
crypto/tls for https, where servers and clients can also speak HTTP/2.

## Functions

```
func Get(url string) Result[Response]
```

Get fetches a URL with a client of its own. Use a Client to reuse
connections.

Uses: net

```
func NewClient() Client
```

NewClient is a Client that trusts the system's certificate authorities, with a 30 second timeout, at most 10 redirects,
bodies up to 100 MB and 16 idle connections per host.

```
func NewRequest(method string, url string) ClientRequest
```

NewRequest is a request with a method and an http:// or https:// URL, and no headers or
body. A bad URL makes Do return Err.

```
func NewServer() Server
```

NewServer is a Server without routes: headers up to 64 KB, bodies up to
10 MB, and timeouts of 10 to 60 seconds.

```
func Post(url string, content_type string, body []byte) Result[Response]
```

Post is Client.Post with a client of its own.

Uses: net

```
func QueryEscape(s string) string
```

QueryEscape makes a string safe to put in a query or a path segment. A space
becomes %20, where Go's url.QueryEscape writes +.

```
func StatusText(code int) string
```

StatusText is the reason phrase of a status code.

## Types

### BodyReader

```
type BodyReader struct { /* unexported fields */ }
```

BodyReader is the body of a request to a HandleStream route, an io.Reader.
It is good until the handler returns: from then on every Read is an Err.

```
func (b mut BodyReader) Read(buf mut []byte) Result[int]
```

Read gives the next bytes of the body, up to len(buf), and 0 at its end. It
waits at most Server.ReadTimeout for them. A body that is cut short, badly
chunked or over the limit is an Err, and so is every Read after that one. The
first Read sends "100 Continue" to a client that waits for it.

```
func (b mut BodyReader) SetLimit(n int)
```

SetLimit sets how many bytes the whole body may have, in place of
Server.MaxBodyBytes.

```
func (b BodyReader) Share() BodyReader
```

Share is another handle to the same body, for what keeps its reader, such as
gzip.NewReader(body.Share()). It too is good until the handler returns.

### Client

```
type Client struct {
	Timeout time.Duration
	MaxRedirects int
	MaxBodyBytes int
	MaxIdlePerHost int
	TLS tls.Config
	HTTP2 bool
	// unexported fields
}
```

Client keeps connections for reuse. Share one between tasks.

```
func (c Client) CloseIdle()
```

CloseIdle drops the connections kept for reuse.

```
func (c Client) Do(r ClientRequest) Result[Response]
```

Do sends a request and reads the whole response, following redirects. A
status such as 404 is not an error. A redirect from https to http that would
send the body again is an error.

Uses: net

```
func (c Client) Get(url string) Result[Response]
```

Get fetches a URL. It blocks until the body is read, and returns Err if the
exchange fails; a status such as 404 is not an error.

Uses: net

```
func (c Client) Open(r ClientRequest) Result[StreamResponse]
```

Open sends a request like Do, but returns once the response's header has
arrived: the body is read from the result, piece by piece. Redirects are
followed. Client.Timeout covers everything up to the header, and then each
Read. MaxBodyBytes doesn't apply.

Uses: net

```
func (c Client) Post(url string, content_type string, body []byte) Result[Response]
```

Post sends body to a URL with the given Content-Type. It blocks, and returns
Err as Get does.

Uses: net

```
func [R io.Reader] (c Client) Upload(r ClientRequest, body mut R, length int) Result[StreamResponse]
```

Upload is Open with the request body read from body as it is sent: length
bytes of it, sent with a Content-Length, or with length -1 all of it, in
chunks. r.Body must be empty. Client.Timeout limits each read and write, not
the whole exchange.

Such a body can't be sent twice, so a redirect that would need it again (307,
308, or 301 and 302 other than for POST) is an Err, and once some of it has
been sent the request isn't retried on a new connection. A server that
refuses an upload may close the connection before its answer is read, which
is then an Err; SetHeader("Expect", "100-continue") asks first.

Uses: net

### ClientRequest

```
type ClientRequest struct {
	Method string
	URL string
	Body []byte
	// unexported fields
}
```

ClientRequest is a request to send. Make one with NewRequest.

```
func (r mut ClientRequest) SetHeader(name string, value string)
```

SetHeader adds a header line. With no Accept-Encoding set, the client asks
for gzip and decompresses what comes. Host and the framing headers are the
client's to set, and a second Authorization replaces the first. A bad name or value makes Do fail. Authorization, Cookie and
Proxy-Authorization are left out from the first redirect to another host or
scheme on.

### Request

```
type Request struct {
	Method string
	Path string
	Query string
	Proto string
	Body []byte
	RemoteAddr string
	// unexported fields
}
```

Request is what a client sent, as handed to a handler.

```
func (r Request) Header(name string) &string
```

Header gives the first value of a header, "" if it isn't there. The name's
case doesn't matter.

```
func (r Request) Param(name string) &string
```

Param gives what the route's {name} matched, decoded.

```
func (r Request) QueryParam(name string) Option[string]
```

QueryParam gives the first value of name in the query, decoded.

### Response

```
type Response struct {
	Status int
	Proto string
	URL string
	Body []byte
	// unexported fields
}
```

Response is what a server answered. The body has been read already, and
decompressed if the client asked for gzip and got it: the Content-Encoding and
Content-Length headers are then gone.

```
func (r Response) Header(name string) &string
```

Header gives the first value of a header, "" if it isn't there.

```
func (r Response) Text() string
```

Text is the body as a string.

### ResponseWriter

```
type ResponseWriter struct { /* unexported fields */ }
```

ResponseWriter collects a response. It is sent with a Content-Length when the
handler returns, or in chunks once more than 64 KiB has been written or
Flush is called. With Server.Compress it may be sent gzipped.

```
func (w mut ResponseWriter) Error(code int, message string)
```

Error replaces the response with a plain message.

Uses: nothing

```
func (w mut ResponseWriter) Flush() Result[void]
```

Flush sends what has been written so far.

```
func (w mut ResponseWriter) SetHeader(name string, value string)
```

SetHeader adds a header line. Names and values with line breaks or other
control bytes are refused, as are the framing headers the server sets.
"Connection: close" ends the connection after this response.

Uses: nothing

```
func (w mut ResponseWriter) Write(data []byte) Result[int]
```

Write adds to the body. With WriteString it makes the writer an io.Writer and
a target for fmt.Fprintf.

```
func (w mut ResponseWriter) WriteHeader(code int)
```

WriteHeader sets the status code, 200 if never called. A code below 200 is that
of an interim response, which ends no request: it is refused, and the status is
500.

Uses: nothing

```
func (w mut ResponseWriter) WriteString(s string)
```

WriteString adds s to the response body. More than 64 KB is flushed to the
client as it goes.

### Server

```
type Server struct {
	MaxHeaderBytes int
	MaxBodyBytes int
	MaxConns int
	MaxConnsPerIP int
	ReadHeaderTimeout time.Duration
	ReadTimeout time.Duration
	WriteTimeout time.Duration
	IdleTimeout time.Duration
	ShutdownTimeout time.Duration
	Compress bool
	HTTP2 bool
	ContainPanics bool
	// unexported fields
}
```

Server routes requests to handlers, within the limits in its fields.

```
func (s mut Server) Handle(pattern string, handler own func(Request, mut ResponseWriter) Result[void])
```

Handle adds a route. A pattern is "/path" or "METHOD /path"; a segment
"{name}" matches any one segment and a final "{name...}" the rest. The most
literal match wins. A bad pattern panics.

If the handler returns Err, the answer is 500. A panic in the handler ends the
program, as anywhere else, unless ContainPanics is set. Then it is reported on
stderr, the answer is 500 and only that request ends. Nothing is unwound, so
what the request held is leaked and a Mutex it was changing can't be used
again: docs/CONCURRENCY.md, "Panics in handlers", has the whole list. Return Err
for errors that you expect.

```
func (s mut Server) HandleStream(pattern string, handler own func(Request, mut BodyReader, mut ResponseWriter) Result[void])
```

HandleStream is Handle for a route whose handler reads the request body
itself, from body, as it arrives: Request.Body is empty. MaxBodyBytes still
limits the body unless the handler calls body.SetLimit. Going over it, like a
body that is cut short or badly chunked, is an Err from Read; a handler that
returns that Err answers 413, 400 or 408. What a handler leaves unread is
thrown away if it has all arrived and is at most 256 KB; else the response
says "Connection: close". So does one that is flushed before the body has
been read to its end.

A client that waits for "100 Continue" is asked by the first Read, so read
before the response is flushed: after that such a Read is an Err.

On such a route ReadTimeout and WriteTimeout limit each read and each write,
not the whole request and response, so that long transfers aren't cut off.

```
func (s Server) ListenAndServe(address string) Result[void]
```

ListenAndServe listens on a TCP address and serves. It blocks, and returns
Err if it cannot listen or accepting fails.

Uses: net, stdio

```
func (s Server) ListenAndServeTLS(address string, certFile string, keyFile string) Result[void]
```

ListenAndServeTLS is ListenAndServe for https, with a certificate and its key
from PEM files.

Uses: files, net, stdio

```
func (s Server) Serve(l net.Listener) Result[void]
```

Serve is ServeUntil with no stop signal.

Uses: net, stdio

```
func (s Server) ServeTLS(l own net.Listener, certFile string, keyFile string) Result[void]
```

ServeTLS serves https on l, with a certificate (followed by any intermediate
ones) and its key from PEM files.

Uses: files, net, stdio

```
func [T any] (s Server) ServeTLSUntil(l tls.Listener, stop chan T) Result[void]
```

ServeTLSUntil is ServeUntil for https.

Uses: net, stdio

```
func [T any] (s Server) ServeUntil(l net.Listener, stop chan T) Result[void]
```

ServeUntil accepts connections until a value is sent on stop, which may come
from signal.Notify, or it is closed. Then requests in progress get
ShutdownTimeout to finish and idle connections are closed. Each connection is
a task.

Uses: net, stdio

### StreamResponse

```
type StreamResponse struct {
	Status int
	Proto string
	URL string
	// unexported fields
}
```

StreamResponse is a response whose body is read as it arrives, an io.Reader.
Make one with Client.Open or Client.Upload. Once the body has been read to
its end the connection is kept for reuse; dropped before that, it is closed.

```
func (r StreamResponse) Header(name string) &string
```

Header gives the first value of a header, "" if it isn't there.

```
func (r mut StreamResponse) Read(buf mut []byte) Result[int]
```

Read gives the next bytes of the body, up to len(buf), and 0 at its end. It
waits at most Client.Timeout for them. A body that is cut short or damaged is
an Err, and so is every Read after that one. Nothing limits the total, which
for a gzipped body can be far larger than what was sent: count it, if the
server isn't trusted.
