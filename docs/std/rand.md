---
title: "Package rand"
description: "Package rand: random numbers. Rand is xoshiro256++, fast and good for"
---

# Package rand

Package rand: random numbers. Rand is xoshiro256++, fast and good for
simulations and games, not for secrets. Use Secure and SecureIntn for keys,
tokens and passwords: they ask the operating system every time.

## Functions

```
func New(seed uint64) Rand
```

New gives the same sequence for the same seed.

```
func NewSeeded() Rand
```

NewSeeded takes its seed from the operating system.

Uses: random

```
func Secure(buf mut []byte)
```

Secure fills buf with random bytes from the operating system.

Uses: random

```
func SecureIntn(n int) int
```

SecureIntn is Intn with operating system randomness. n must be positive.

Uses: random

```
func Shuffle[T any](r mut Rand, xs mut []T)
```

Shuffle puts xs in random order.

## Types

### Rand

```
type Rand struct { /* unexported fields */ }
```

Rand is the state of a random number generator.

```
func (r mut Rand) Bool() bool
```

Bool returns true or false with equal chance.

```
func (r mut Rand) Float64() float64
```

Float64 is in [0, 1).

```
func (r mut Rand) Intn(n int) int
```

Intn gives a number in [0, n), each equally likely. n must be positive.

```
func (r mut Rand) Range(lo int, hi int) int
```

Range gives a number in [lo, hi).

```
func (r mut Rand) Uint64() uint64
```

Uint64 returns 64 random bits.
