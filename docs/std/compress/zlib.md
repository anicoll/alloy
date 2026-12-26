---
title: "Package compress/zlib"
description: "Package zlib reads and writes zlib streams (RFC 1950): DEFLATE with a two"
---

# Package compress/zlib

Package zlib reads and writes zlib streams (RFC 1950): DEFLATE with a two
byte header and an Adler-32 checksum. Preset dictionaries are not supported.


```go
small := zlib.Compress(data, flate.DefaultCompression)?
back := zlib.Decompress(small, 1 << 20)? // at most 1 MB
```

Writer and Reader work in pieces over any io.Writer and io.Reader.

## Functions

```
func Compress(data []byte, level int) Result[[]byte]
```

Compress gives data as a zlib stream. level is as for flate.NewWriter. Err
only if it isn't a level.

```
func Decompress(data []byte, limit int) Result[[]byte]
```

Decompress gives what a zlib stream holds. It is an Err if that is more than
limit bytes, if anything is damaged or cut short, or if something follows the
stream. Give the largest size that you expect: a few bytes of input can stand
for gigabytes.

```
func NewReader(r own io.Reader) Result[Reader]
```

NewReader decompresses what comes from r, which it keeps. It reads the
header: Err if that isn't there.

```
func NewWriter(w own io.Writer, level int) Result[Writer]
```

NewWriter writes a zlib stream to w, which it keeps. level is as for
flate.NewWriter.

## Types

### Reader

```
type Reader struct { /* unexported fields */ }
```

Reader decompresses a zlib stream as it is read. It is an io.Reader. It reads
ahead, so bytes that follow the stream in its source are lost.

```
func (z mut Reader) Read(buf mut []byte) Result[int]
```

Read gives up to len(buf) decompressed bytes; 0 at the end of the stream. The
checksum is checked at the end, so data that was given before an Err may be
wrong. After an Err every Read gives the same one. Nothing limits the total:
count it, if the source isn't trusted.

### Writer

```
type Writer struct { /* unexported fields */ }
```

Writer compresses what is written to it. Call Close when done: without it the
stream has no end, and a reader says it was cut short.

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
