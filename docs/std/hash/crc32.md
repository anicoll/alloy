---
title: "Package hash/crc32"
description: "Package crc32 is the CRC-32 checksum with the IEEE polynomial. It uses the"
---

# Package hash/crc32

Package crc32 is the CRC-32 checksum with the IEEE polynomial. It uses the
processor's carry-less multiplication (x86-64) or CRC32 instructions (arm64)
where there are any, and tables, eight bytes at a time, where not.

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
