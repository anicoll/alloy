---
title: "Package crypto/hmac"
description: "Package hmac implements HMAC (RFC 2104): a tag that shows that a message was"
---

# Package crypto/hmac

Package hmac implements HMAC (RFC 2104): a tag that shows that a message was
made by someone who has the key.


```go
m := hmac.New(sha256.New(), key)
_ = m.Write(message)
tag := m.Sum([]byte{})
```

Check a tag that was received with Equal, never with == or a loop of your
own: the time those take tells an attacker how much of a guess was right.

## Functions

```
func Equal(a []byte, b []byte) bool
```

Equal reports whether a and b are the same bytes. The time it takes depends
on their lengths and not on what is in them.

```
func New[H Hash](h own H, key []byte) HMAC[H]
```

New is an HMAC with nothing written yet. h must be a hash with nothing
written to it, as sha256.New() makes; key may have any length.

## Types

### HMAC

```
type HMAC[H Hash] struct { /* unexported fields */ }
```

HMAC is a tag computation in progress. It holds what was derived from the
key, not the key.

```
func (m mut HMAC[H]) Reset()
```

Reset forgets the message, to start another one with the same key.

```
func (m HMAC[H]) Sum(b []byte) []byte
```

Sum appends the tag of what was written to b. More may be written afterwards.

```
func (m mut HMAC[H]) Write(data []byte) Result[int]
```

Write adds data to the message. It never returns Err.

```
func (m mut HMAC[H]) WriteString(s string) Result[int]
```

WriteString adds s to the message. It never returns Err.

### Hash

```
type Hash interface {
	mut Write(data []byte) Result[int]
	mut WriteString(s string) Result[int]
	Sum(b []byte) []byte
	BlockSize() int
}
```

Hash is what HMAC needs from a hash function. The Digest types of
crypto/sha256, crypto/sha512, crypto/sha1 and crypto/md5 have it.
