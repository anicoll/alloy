---
title: "Package io"
description: "Package io: the interfaces byte streams share, and helpers over them."
---

# Package io

Package io: the interfaces byte streams share, and helpers over them.
os.File, net.Conn and bufio's sources all go through these.

## Functions

```
func Copy(dst mut Writer, src mut Reader) Result[int]
```

Copy moves everything from src to dst and returns the number of bytes.

```
func ReadAll(r mut Reader) Result[[]byte]
```

ReadAll reads to the end of the stream.

```
func ReadFull(r mut Reader, buf mut []byte) Result[int]
```

ReadFull fills buf. The result is short only if the stream ended.

## Types

### Reader

```
type Reader interface {
	mut Read(buf mut []byte) Result[int]
}
```

Reader fills at most len(buf) bytes of buf and returns how many. 0 means the
end of the stream; a count outside 0..len(buf) stops whoever is reading.

### Writer

```
type Writer interface {
	mut Write(data []byte) Result[int]
}
```

Writer writes all of data, or returns an error.
