---
title: "Package crypto/aead"
description: "Package aead encrypts messages so that they can't be read and can't be"
---

# Package crypto/aead

Package aead encrypts messages so that they can't be read and can't be
changed unnoticed (authenticated encryption), with AES-256-GCM.


```go
key := aead.NewKey()
sealed := key.Seal(message, []byte("user 7"))?
message := key.Open(sealed, []byte("user 7"))?
```

The second argument is data that is not encrypted and not part of the result,
but that Open must be given again, byte for byte: what the message belongs
to, so that it can't be passed off as something else. It may be empty.

The work is done by the system's OpenSSL 3, loaded at the first Seal or Open,
as for crypto/tls. Without it they return an error that says what to install.

## Constants

```
const KeySize = 32
```

bytes in a key

```
const Overhead = 28
```

how much longer Seal's result is than the message

## Functions

```
func KeyFrom(bytes []byte) Result[Key]
```

KeyFrom makes a key of exactly KeySize bytes, which must be secret and as
good as random: not a password.

```
func NewKey() Key
```

NewKey makes a random key.

Uses: random

## Types

### Key

```
type Key struct { /* unexported fields */ }
```

Key is a secret key. It is cleared from memory when dropped; the bytes it was
made from are the caller's to clear.

One key may seal at most 2^32 messages (about four billion), counted over
every program that uses it: the nonces are random, and after that the chance
that two are the same is no longer negligible, which would give away both
messages and let an attacker forge others. Use a new key before then.

```
func (k Key) Open(sealed []byte, additional []byte) Result[[]byte]
```

Open gives back what Seal encrypted with this key and the same additional
data. It is an Err if sealed or additional differ in any way from that, and
then nothing of the message is given out.

```
func (k Key) Seal(plaintext []byte, additional []byte) Result[[]byte]
```

Seal encrypts plaintext. The result is a random 12 byte nonce, the encrypted
message and a 16 byte tag, Overhead bytes more than plaintext in all.

Uses: nothing

```
func (k Key) String() string
```

String is what fmt prints for a Key: the same for all of them, and nothing
of the key.
