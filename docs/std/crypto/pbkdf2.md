---
title: "Package crypto/pbkdf2"
description: "Package pbkdf2 implements PBKDF2 (RFC 8018): a password made into a key"
---

# Package crypto/pbkdf2

Package pbkdf2 implements PBKDF2 (RFC 8018): a password made into a key
of the length asked for, by hashing it with a salt again and again.


```go
dk := pbkdf2.Key(sha256.New(), "password", salt, 4096, 32)?
```

Like hmac.New, Key takes a new hash (sha256.New(), not the function that
makes one). The hash is used through crypto/hmac, with the password as the HMAC
key: any hash that hmac accepts will do, as sha256, sha512, sha1 and md5
make them. Remember to get a good random salt: at least 8 bytes is recommended
by the RFC. A higher iteration count makes guessing the password slower,
and derivation slower too, in the same proportion.

PBKDF2-HMAC-SHA256 is the first step of SCRAM-SHA-256 (RFC 7677), the
login PostgreSQL and MongoDB ask for by default.

## Functions

```
func Key[H hmac.Hash](h own H, password string, salt []byte, iter int, keyLength int) Result[[]byte]
```

Key derives a key of keyLength bytes from password and salt with iter
rounds of HMAC, as PBKDF2 (RFC 8018) describes: for each block of the
result, salt and the block number are hashed with the password, and that
is hashed again iter-1 times, XORing every round into the block. h must
be a hash with nothing written to it, as sha256.New() makes.

It is Err if iter or keyLength is not positive, or the key would need
more blocks than the RFC allows.
