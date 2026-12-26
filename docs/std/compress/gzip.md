---
title: "Package compress/gzip"
description: "Package gzip reads and writes gzip files and streams (RFC 1952)."
---

# Package compress/gzip

Package gzip reads and writes gzip files and streams (RFC 1952).


```go
small := gzip.Compress(data, flate.DefaultCompression)?
back := gzip.Decompress(small, 1 << 20)? // at most 1 MB
```

Writer and Reader work in pieces over any io.Writer and io.Reader.

A gzip stream is one or more members, each with its own header and
checksum; reading gives what they hold one after another. Anything else after
a member, zero bytes too, is an Err.

## Functions

```
func Compress(data []byte, level int) Result[[]byte]
```

Compress gives data as a gzip stream of one member, without a name or time.
level is as for flate.NewWriter. Err only if it isn't a level.

```
func Decompress(data []byte, limit int) Result[[]byte]
```

Decompress gives what gzip data holds, all members of it. It is an Err if
that is more than limit bytes, or if anything is damaged or cut short. Give
the largest size that you expect: a few bytes of input can stand for
gigabytes.

```
func NewReader(r own io.Reader) Result[Reader]
```

NewReader decompresses what comes from r, which it keeps. It reads the first
header: Err if that isn't there.

```
func NewWriter(w own io.Writer, level int) Result[Writer]
```

NewWriter writes a gzip stream to w, which it keeps. level is as for
flate.NewWriter.

## Types

### Header

```
type Header struct {
	Comment string
	Extra []byte
	ModTime time.Time
	Name string
	OS byte
}
```

Header is what a member says about its data. All of it is optional. Name and
Comment are stored as Latin-1, so they can't hold other characters or a zero
byte.

### Reader

```
type Reader struct {
	Header
	// unexported fields
}
```

Reader decompresses a gzip stream as it is read. It is an io.Reader. Its
Header is that of the member being read.

```
func (z mut Reader) Read(buf mut []byte) Result[int]
```

Read gives up to len(buf) decompressed bytes; 0 at the end of the input. A
member's checksum is checked when its end is reached, so data that was given
before an Err may be wrong. After an Err every Read gives the same one.
Nothing limits the total: count it, if the source isn't trusted.

### Writer

```
type Writer struct {
	Header
	// unexported fields
}
```

Writer compresses what is written to it into one gzip member. Set the Header
fields before the first Write, Flush or Close. Call Close when done: without
it the stream has no end, and a reader says it was cut short.

```
func (z mut Writer) Close() Result[void]
```

Close ends the stream. It doesn't close the destination. Closing again does
nothing.

```
func (z mut Writer) Flush() Result[void]
```

Flush writes out everything given so far, so that a reader of the other end
can decompress it. Doing that often makes the output larger.

```
func (z mut Writer) Write(data []byte) Result[int]
```

Write compresses data. Output is written in large pieces, not at once. After
a failed write to the destination every call gives that Err.
