---
title: "Package strings"
description: "Package strings. Functions that only cut a string down return a borrowed"
---

# Package strings

Package strings. Functions that only cut a string down return a borrowed
window (&string) and allocate nothing.

## Functions

```
func Contains(s string, sub string) bool
```

Contains reports whether sub occurs in s.

```
func ContainsAny(s string, chars string) bool
```

ContainsAny reports whether any rune of chars occurs in s.

```
func ContainsRune(s string, r rune) bool
```

ContainsRune reports whether r occurs in s.

```
func Count(s string, sub string) int
```

Count counts non-overlapping occurrences; an empty sub counts runes + 1.

```
func Cut(s string, sep string) Option[(&string, &string)]
```

Cut splits s around the first sep: the text before it and the text after.
It is None if sep is not in s.


```go
if Some((key, value)) := strings.Cut(line, "=") { .. }
```

```
func EqualFold(a string, b string) bool
```

EqualFold reports whether a and b are equal when case is ignored.

```
func Fields(s string) []string
```

Fields splits around runs of white space, as unicode.IsSpace has it.

```
func HasPrefix(s string, prefix string) bool
```

HasPrefix reports whether s starts with prefix.

```
func HasSuffix(s string, suffix string) bool
```

HasSuffix reports whether s ends with suffix.

```
func Index(s string, sub string) int
```

Index is the byte position of the first sub in s, or -1.

```
func IndexAny(s string, chars string) int
```

IndexAny is the byte position of the first rune of s that is in chars, or
-1.

```
func IndexByte(s string, c byte) int
```

IndexByte is the position of the first byte c in s, or -1.

```
func IndexRune(s string, r rune) int
```

IndexRune is the byte position of the first r in s, or -1.

```
func Join(elems []string, sep string) string
```

Join concatenates elems with sep between them.

```
func LastIndex(s string, sub string) int
```

LastIndex is the byte position of the last sub in s, or -1.

```
func LastIndexByte(s string, c byte) int
```

LastIndexByte is the position of the last byte c in s, or -1.

```
func Repeat(s string, count int) string
```

Repeat returns s written count times. It panics if count is negative.

```
func Replace(s string, old string, new string, n int) string
```

Replace replaces the first n occurrences of old; n < 0 means all.

```
func ReplaceAll(s string, old string, new string) string
```

ReplaceAll returns s with every old replaced by new.

```
func Split(s string, sep string) []string
```

Split cuts s at every sep.

```
func SplitN(s string, sep string, n int) []string
```

SplitN splits around sep into at most n parts; n < 0 means all.

```
func ToLower(s string) string
```

ToLower returns s in lower case.

```
func ToUpper(s string) string
```

ToUpper returns s in upper case.

```
func Trim(s string, cutset string) &string
```

Trim cuts the runes in cutset off both ends.

```
func TrimLeft(s string, cutset string) &string
```

TrimLeft cuts the runes in cutset off the start.

```
func TrimPrefix(s string, prefix string) &string
```

TrimPrefix returns s without prefix, or all of s if it does not start with
it.

```
func TrimRight(s string, cutset string) &string
```

TrimRight cuts the runes in cutset off the end.

```
func TrimSpace(s string) &string
```

TrimSpace cuts white space, as unicode.IsSpace has it, off both ends.

```
func TrimSuffix(s string, suffix string) &string
```

TrimSuffix returns s without suffix, or all of s if it does not end with it.

## Types

### Builder

```
type Builder struct { /* unexported fields */ }
```

Builder builds a string piece by piece. Its zero value is ready to use.

```
func (b own Builder) Build() string
```

Build turns the builder into its string without copying.

```
func (b mut Builder) Grow(n int)
```

Grow makes room for n more bytes.

```
func (b Builder) Len() int
```

Len is the number of bytes written.

```
func (b mut Builder) Reset()
```

Reset empties the builder and keeps its space.

```
func (b Builder) String() string
```

String copies the contents out.

```
func (b Builder) View() &string
```

View borrows the contents without copying.

```
func (b mut Builder) Write(p []byte)
```

Write appends bytes.

```
func (b mut Builder) WriteByte(c byte)
```

WriteByte appends one byte.

```
func (b mut Builder) WriteRune(r rune)
```

WriteRune appends r encoded as UTF-8.

```
func (b mut Builder) WriteString(s string)
```

WriteString appends s.
