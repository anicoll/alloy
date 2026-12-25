---
title: "Package bufio"
description: "Package bufio: buffered reading and writing of files, sockets and anything"
---

# Package bufio

Package bufio: buffered reading and writing of files, sockets and anything
else that is an io.Reader or io.Writer.

## Functions

```
func NewReader(f os.File) Reader
```

NewReader returns a Reader that reads from f. The caller's f stays open and
usable.

```
func NewReaderFrom(f own io.Reader) Reader
```

NewReaderFrom reads lines from any reader, which it keeps.

```
func NewScanner(f os.File) Scanner
```

NewScanner returns a Scanner that reads lines from f. The caller's f stays
open and usable.

```
func NewScannerFrom(f own io.Reader) Scanner
```

NewScannerFrom scans any reader, which it keeps.

```
func NewWriter(f os.File) Writer
```

NewWriter returns a buffered Writer on f. The caller's f stays open and
usable.

```
func NewWriterTo(f own io.Writer) Writer
```

NewWriterTo buffers writes to any writer, which it keeps.

## Types

### Reader

```
type Reader struct { /* unexported fields */ }
```

Reader reads lines as owned strings and reports errors.

```
func (r mut Reader) ReadLine() Result[Option[string]]
```

ReadLine gives the next line without its newline, or None at end of input.

### Scanner

```
type Scanner struct { /* unexported fields */ }
```

Scanner reads lines, or words after SplitWords. Text borrows from the
scanner's buffer, so it is gone at the next Scan; clone it to keep it.

```
func (s Scanner) Bytes() &[]byte
```

Bytes is the last line or word as bytes, borrowed from the buffer until the
next Scan.

```
func (s Scanner) Err() Option[error]
```

Err is the read error that stopped Scan, or None at a normal end of input.

```
func (s mut Scanner) Scan() bool
```

Scan advances to the next line (without its "\n" or "\r\n"). It returns false
at end of input.

```
func (s mut Scanner) SplitWords()
```

SplitWords makes Scan return words separated by white space instead of
lines.

```
func (s Scanner) Text() &string
```

Text is the last line or word, borrowed from the buffer until the next Scan.
Clone it to keep it.

### Writer

```
type Writer struct { /* unexported fields */ }
```

Writer collects output and writes it in large pieces. It flushes when
dropped; call Flush to see errors.

```
func (w mut Writer) Flush() Result[void]
```

Flush writes out what is buffered.

```
func (w mut Writer) Write(data []byte)
```

Write appends data to the buffer, writing it out when full.

```
func (w mut Writer) WriteByte(c byte)
```

WriteByte appends one byte.

```
func (w mut Writer) WriteString(s string)
```

WriteString appends s.
