---
title: "Package crypto/sha1"
description: "Package sha1 implements SHA-1. It is broken as a security measure."
---

# Package crypto/sha1

Package sha1 implements SHA-1. It is broken as a security measure.

## Constants

```
const Size = 20
```

bytes in a digest

```
const BlockSize = 64
```

bytes hashed at a time

## Functions

```
func New() Digest
```

New is a Digest with nothing written yet.

Deprecated: SHA-1 is broken as a security measure; use crypto/sha256.

```
func Sum(data []byte) [20]byte
```

Sum is the digest of data.

Deprecated: SHA-1 is broken as a security measure; use crypto/sha256.

## Types

### Digest

```
type Digest struct { /* unexported fields */ }
```

A Digest is a SHA-1 computation in progress.

```
func (d Digest) BlockSize() int
```

BlockSize is the number of bytes hashed at a time.

```
func (d Digest) Size() int
```

Size is the number of bytes in the digest.

```
func (d Digest) Sum(b []byte) []byte
```

Sum appends the digest of what was written to b.

```
func (d mut Digest) Write(data []byte) Result[int]
```

Write adds data to what is hashed. It never returns Err.

```
func (d mut Digest) WriteString(s string) Result[int]
```

WriteString adds s to what is hashed. It never returns Err.
