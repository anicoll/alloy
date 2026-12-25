---
title: "Package hash/crc32"
description: "Package crc32 is the CRC-32 checksum with the IEEE polynomial, eight bytes at a"
---

# Package hash/crc32

Package crc32 is the CRC-32 checksum with the IEEE polynomial, eight bytes at a
time.

## Constants

```
const Size = 4
```

bytes in a checksum

## Functions

```
func ChecksumIEEE(data []byte) uint32
```

ChecksumIEEE is the checksum of data.

```
func Update(crc uint32, data []byte) uint32
```

Update adds data to a checksum.
