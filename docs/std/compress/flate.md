---
title: "Package compress/flate"
description: "Package flate reads and writes DEFLATE streams (RFC 1951). Most data wants"
---

# Package compress/flate

Package flate reads and writes DEFLATE streams (RFC 1951). Most data wants
compress/gzip or compress/zlib instead, which add a header and a checksum:
a damaged DEFLATE stream can decode to the wrong bytes without an error.


```go
small := flate.Compress(data, flate.DefaultCompression)?
back := flate.Decompress(small, 1 << 20)? // at most 1 MB
```

Writer and Reader work in pieces over any io.Writer and io.Reader.

## Constants

```
const DefaultCompression = -1
```

DefaultCompression is level 6.

```
const (
	NoCompression = 0
)
```

NoCompression stores the data as it is, in DEFLATE's framing.

```
const (
	BestSpeed = 1
)
```

BestSpeed is the fastest level that compresses.

```
const (
	BestCompression = 9
)
```

BestCompression is the slowest level, with the smallest output.

## Functions

```
func Compress(data []byte, level int) Result[[]byte]
```

Compress gives data as a DEFLATE stream. Err only if level isn't one.

```
func Decompress(data []byte, limit int) Result[[]byte]
```

Decompress gives what a DEFLATE stream holds. It is an Err if that is more
than limit bytes, if the stream is damaged or cut short, or if something
follows it. Give the largest size that you expect: a few bytes of input can
stand for gigabytes.

```
func NewReader(r own io.Reader) Reader
```

NewReader decompresses what comes from r, which it keeps.

```
func NewWriter(w own io.Writer, level int) Result[Writer]
```

NewWriter writes a DEFLATE stream to w, which it keeps. level is one of the
constants above or 1 to 9.

## Types

### Reader

```
type Reader struct { /* unexported fields */ }
```

Reader decompresses a DEFLATE stream as it is read. It is an io.Reader. It
reads ahead, so bytes that follow the stream in its source are lost.

```
func (r mut Reader) Read(buf mut []byte) Result[int]
```

Read gives up to len(buf) decompressed bytes; 0 at the end of the stream.
After an Err every Read gives the same one. Nothing limits the total: count
it, if the source isn't trusted.

### TooLong

```
type TooLong struct {
	Limit int
}
```

TooLong is the error for output that passes the limit asked for.

```
func (t TooLong) Error() string
```

Error is the text of the error.

```
func (t TooLong) Kind() errors.Kind
```

Kind says what sort of failure it is, for errors.Is.

### Writer

```
type Writer struct { /* unexported fields */ }
```

Writer compresses what is written to it. Call Close when done: without it the
stream has no end, and a reader says it was cut short.

```
func (w mut Writer) Close() Result[void]
```

Close ends the stream. It doesn't close the destination. Closing again does
nothing.

```
func (w mut Writer) Flush() Result[void]
```

Flush writes out everything given so far, so that a reader of the other end
can decompress it. Doing that often makes the output larger.

```
func (w mut Writer) Write(data []byte) Result[int]
```

Write compresses data. Output is written in large pieces, not at once. After
a failed write to the destination every call gives that Err.
