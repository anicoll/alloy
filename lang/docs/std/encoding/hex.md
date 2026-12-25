---
title: "Package encoding/hex"
description: "Package hex reads and writes hexadecimal."
---

# Package encoding/hex

Package hex reads and writes hexadecimal.

## Functions

```
func DecodeString(s string) Result[[]byte]
```

DecodeString is the bytes that s spells, two digits each, in either case.
An odd length or another character is Err.

```
func Dump(data []byte) string
```

Dump is the form of hexdump -C.

```
func EncodeToString(src []byte) string
```

EncodeToString writes each byte as two digits.
