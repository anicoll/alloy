---
title: "Package crypto/md5"
description: "Package md5 implements MD5. It is broken as a security measure."
---

# Package crypto/md5

Package md5 implements MD5. It is broken as a security measure.

## Constants

```
const Size = 16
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

```
func Sum(data []byte) [16]byte
```

Sum is the digest of data.

## Types

### Digest

```
type Digest struct { /* unexported fields */ }
```

A Digest is a MD5 computation in progress.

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
