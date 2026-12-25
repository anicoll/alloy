---
title: "Package bytes"
description: "Package bytes is package strings for []byte. Functions that only cut return a"
---

# Package bytes

Package bytes is package strings for []byte. Functions that only cut return a
borrowed window; ones that build make new lists.

## Functions

```
func Compare(a []byte, b []byte) int
```

Compare is -1, 0 or 1 as a sorts before, the same as, or after b.

```
func Contains(b []byte, sub []byte) bool
```

Contains reports whether sub is in b.

```
func ContainsAny(b []byte, chars string) bool
```

ContainsAny reports whether any of the characters in chars is in b.

```
func Count(b []byte, sep []byte) int
```

Count is how often sep occurs in b without overlapping; for an empty sep,
one more than the number of UTF-8 characters.

```
func Equal(a []byte, b []byte) bool
```

Equal reports whether a and b have the same bytes.

```
func EqualFold(a []byte, b []byte) bool
```

EqualFold reports whether a and b are equal when case is ignored.

```
func Fields(b []byte) [][]byte
```

Fields splits b around runs of white space. The pieces are new lists.

```
func HasPrefix(b []byte, prefix []byte) bool
```

HasPrefix reports whether b starts with prefix.

```
func HasSuffix(b []byte, suffix []byte) bool
```

HasSuffix reports whether b ends with suffix.

```
func Index(b []byte, sep []byte) int
```

Index is where sep first starts in b, or -1.

```
func IndexByte(b []byte, c byte) int
```

IndexByte is where c first is in b, or -1.

```
func Join(parts [][]byte, sep []byte) []byte
```

Join makes a new list of the parts with sep between them.

```
func LastIndex(b []byte, sep []byte) int
```

LastIndex is where sep last starts in b, or -1.

```
func NewBuffer(data own []byte) Buffer
```

NewBuffer is a Buffer that takes over data and reads from its start.

```
func NewBufferString(s string) Buffer
```

NewBufferString is a Buffer holding a copy of s.

```
func Repeat(b []byte, count int) []byte
```

Repeat is a new list of b count times over. A negative count panics.

```
func Replace(b []byte, old []byte, new []byte, n int) []byte
```

Replace is a new list with the first n occurrences of old replaced by new;
all of them if n < 0.

```
func ReplaceAll(b []byte, old []byte, new []byte) []byte
```

ReplaceAll is a new list with every occurrence of old replaced by new.

```
func Split(b []byte, sep []byte) [][]byte
```

Split cuts b at every sep. The pieces are new lists, not windows of b.

```
func SplitN(b []byte, sep []byte, n int) [][]byte
```

SplitN is Split into at most n pieces, the last with the rest; all of them
if n < 0, none if n is 0. The pieces are new lists.

```
func ToLower(b []byte) []byte
```

ToLower is a new list with the letters in lower case.

```
func ToUpper(b []byte) []byte
```

ToUpper is a new list with the letters in upper case.

```
func Trim(b []byte, cutset string) &[]byte
```

Trim is b without the characters of cutset at either end, borrowed from b.

```
func TrimLeft(b []byte, cutset string) &[]byte
```

TrimLeft is b without leading characters of cutset, borrowed from b.

```
func TrimPrefix(b []byte, prefix []byte) &[]byte
```

TrimPrefix is b without the prefix, or all of b if it does not start with
it, borrowed from b.

```
func TrimRight(b []byte, cutset string) &[]byte
```

TrimRight is b without trailing characters of cutset, borrowed from b.

```
func TrimSpace(b []byte) &[]byte
```

TrimSpace is b without leading and trailing white space, borrowed from b.

```
func TrimSuffix(b []byte, suffix []byte) &[]byte
```

TrimSuffix is b without the suffix, or all of b if it does not end with it,
borrowed from b.

## Types

### Buffer

```
type Buffer struct { /* unexported fields */ }
```

A Buffer grows as it is written to and is read from the front.

```
func (b Buffer) Bytes() &[]byte
```

Bytes is the unread part.

```
func (b Buffer) Len() int
```

Len is the number of unread bytes.

```
func (b mut Buffer) Read(p mut []byte) int
```

Read moves bytes into p and returns how many; 0 when nothing is left.

```
func (b mut Buffer) ReadString(delim byte) Option[string]
```

ReadString reads up to and including delim; the rest of the buffer if there
is none, and None when the buffer is empty.

```
func (b mut Buffer) Reset()
```

Reset empties the buffer.

```
func (b Buffer) String() string
```

String is a copy of the unread part.

```
func (b mut Buffer) Write(p []byte) Result[int]
```

Write appends p. It never returns Err.

```
func (b mut Buffer) WriteByte(c byte)
```

WriteByte appends c.

```
func (b mut Buffer) WriteRune(r rune)
```

WriteRune appends r as UTF-8.

```
func (b mut Buffer) WriteString(s string) Result[int]
```

WriteString appends s. It never returns Err.
