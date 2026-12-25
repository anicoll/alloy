---
title: "Package encoding/base64"
description: "Package base64 is RFC 4648. base64.StdEncoding, URLEncoding, RawStdEncoding"
---

# Package encoding/base64

Package base64 is RFC 4648. base64.StdEncoding, URLEncoding, RawStdEncoding
and RawURLEncoding are written as in Go.

## Functions

```
func RawStdEncoding() Encoding
```

RawStdEncoding is StdEncoding without padding.

```
func RawURLEncoding() Encoding
```

RawURLEncoding is URLEncoding without padding.

```
func StdEncoding() Encoding
```

StdEncoding uses + and / and pads with =.

```
func URLEncoding() Encoding
```

URLEncoding uses - and _, for URLs and file names, and pads with =.

## Types

### Encoding

```
type Encoding struct { /* unexported fields */ }
```

Encoding is one of the four forms of base64.

```
func (e Encoding) DecodeString(s string) Result[[]byte]
```

DecodeString decodes s, skipping newlines as Go does. Anything else that is
not base64 of this form is Err.

```
func (e Encoding) EncodeToString(src []byte) string
```

EncodeToString encodes src.

```
func (e Encoding) EncodedLen(n int) int
```

EncodedLen is the length of the encoding of n bytes.
