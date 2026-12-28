---
title: "Package math/big"
description: "Package big is arbitrary-precision integers: exact arithmetic past the"
---

# Package math/big

Package big is arbitrary-precision integers: exact arithmetic past the
64 bits of int, for the places that need it, such as crypto/rsa.

Int is a value, not a pointer: it holds a sign and its magnitude as
little-endian uint64 limbs, with no trailing zero limbs, and zero is
always unsigned with no limbs. The zero value is ready to use.

The arithmetic methods overwrite the receiver and take no result back:
z.Add(x, y) leaves the sum in z, and x and y are read, never changed,
so z.Add(z, z) doubles z. There is no aliasing to get wrong: every
result is built in fresh limbs before the receiver is overwritten.
Division by zero, a negative exponent, a non-positive modulus and the
other damaged inputs panic, as in Go; Int's SetString returns an Err
for text it can't read, and Rat's reports failure with false.

Int and Rat are here, not Go's Float. Rat's Num and Denom return
copies, so a caller can change them without touching the Rat.
Arithmetic is schoolbook,
which is fast enough for a 2048-bit modular exponentiation, and the
loops are variable-time: that is fine for public-key work with a
given key, but prime generation and any future private-key work must
be thought about before it is trusted with secrets.

## Functions

```
func ModInverse(x Int, m Int) Option[Int]
```

ModInverse returns x^-1 mod m, in [0, m), or None if no inverse
exists. It panics if m <= 0.

```
func New(x int64) Int
```

New returns x.

```
func NewUint64(x uint64) Int
```

NewUint64 returns x.

```
func ProbablePrime(n Int, r mut rand.Rand, certainty int) bool
```

ProbablePrime reports whether n is prime, to the given certainty:
Miller-Rabin rounds with bases drawn from r, after trial division by
the primes to 97. It is not a proof, and not constant-time.

```
func SetString(s string, base int) Result[Int]
```

SetString reads s in base (0 takes the base from a 0x, 0b, 0o or
leading 0 prefix, as strconv does), with an optional sign, and
returns it. It returns Err for an empty string, a bad digit or a base
outside 2 to 36.

## Types

### Int

```
type Int struct { /* unexported fields */ }
```

Int is an arbitrary-precision integer.

```
func (z mut Int) Abs(x Int)
```

Abs sets z to |x|.

```
func (z mut Int) Add(x Int, y Int)
```

Add sets z to x+y.

```
func (x Int) BitLen() int
```

BitLen returns the number of bits in the magnitude of x: 0 for zero.

```
func (x Int) Bytes() []byte
```

Bytes returns the magnitude of x as big-endian bytes, with no leading
zero byte; empty for zero. The sign is not included: use Sign.

```
func (x Int) Cmp(y Int) int
```

Cmp reports -1, 0 or 1 as x is less than, equal to or greater than y.

```
func (z mut Int) Div(x Int, y Int)
```

Div sets z to the quotient of x/y in Euclidean division: the
remainder Mod(x, y) is never negative. It panics if y is zero.

```
func (z mut Int) Exp(x Int, y Int)
```

Exp sets z to x^y, with 0^0 = 1. It panics if y is negative.

```
func (z mut Int) ExpMod(x Int, y Int, m Int)
```

ExpMod sets z to x^y mod m, with m positive. It panics if y or m is
negative, or if m is zero.

```
func (z mut Int) GCD(x Int, y Int)
```

GCD sets z to the greatest common divisor of x and y, never negative.

```
func (x Int) Int64() (int64, bool)
```

Int64 returns x as an int64, and whether it fits.

```
func (x Int) IsZero() bool
```

IsZero reports whether x is zero.

```
func (z mut Int) Mod(x Int, y Int)
```

Mod sets z to x - Div(x, y)*y, always in [0, |y|). It panics if y is zero.

```
func (z mut Int) Mul(x Int, y Int)
```

Mul sets z to x*y.

```
func (z mut Int) Neg(x Int)
```

Neg sets z to -x.

```
func (z mut Int) Quo(x Int, y Int)
```

Quo sets z to x/y, truncated toward zero, as in Go. It panics if y is zero.

```
func (z mut Int) Rem(x Int, y Int)
```

Rem sets z to x - (x/y)*y for Quo, with the sign of x. It panics if y is zero.

```
func (z mut Int) SetInt64(x int64)
```

SetInt64 sets z to x.

```
func (z mut Int) SetUint64(x uint64)
```

SetUint64 sets z to x.

```
func (x Int) Sign() int
```

Sign returns -1, 0 or 1 as x is negative, zero or positive.

```
func (x Int) String() string
```

String returns x in decimal.

```
func (z mut Int) Sub(x Int, y Int)
```

Sub sets z to x-y.

```
func (x Int) Text(base int) string
```

Text returns x in base 2 to 36, with a leading - for negative values.
It panics for any other base.

```
func (x Int) Uint64() (uint64, bool)
```

Uint64 returns x as a uint64, and whether it fits.

### Rat

```
type Rat struct { /* unexported fields */ }
```

Rat is an arbitrary-precision rational number a/b. It is a value,
like Int: the numerator carries the sign, the denominator is always
positive, and the two have no common factor. The zero value is 0/1
and is ready to use.

```
func (z mut Rat) Abs(x Rat)
```

Abs sets z to |x|.

```
func (z mut Rat) Add(x Rat, y Rat)
```

Add sets z to x+y.

```
func (x Rat) Cmp(y Rat) int
```

Cmp reports -1, 0 or 1 as x is less than, equal to or greater than y.

```
func (x Rat) Denom() Int
```

Denom returns the denominator of x, positive, as a copy that may be
changed freely.

```
func (x Rat) Float32() (float32, bool)
```

Float32 returns x as a float32, rounded to nearest with ties to even,
and whether that float is exact.

```
func (x Rat) Float64() (float64, bool)
```

Float64 returns x as a float64, rounded to nearest with ties to even,
and whether that float is exact.

```
func (x Rat) FloatPrec() (int, bool)
```

FloatPrec returns the number of decimal digits after the point that
x's decimal expansion needs, and whether it ends there: with the
denominator factored as q*2^p2*5^p5, the count is the larger of p2
and p5, and the expansion is exact only when q is 1.

```
func (z mut Rat) Inv(x Rat)
```

Inv sets z to 1/x. It panics if x is zero.

```
func (x Rat) IsInt() bool
```

IsInt reports whether x is a whole number.

```
func (z mut Rat) Mul(x Rat, y Rat)
```

Mul sets z to x*y.

```
func (z mut Rat) Neg(x Rat)
```

Neg sets z to -x.

```
func (x Rat) Num() Int
```

Num returns the numerator of x, as a copy that may be changed freely.

```
func (z mut Rat) Quo(x Rat, y Rat)
```

Quo sets z to x/y. It panics if y is zero.

```
func (x Rat) RatString() string
```

RatString returns x as "a" when the denominator is 1, else "a/b".

```
func (z mut Rat) SetFloat64(f float64)
```

SetFloat64 sets z to the exact value of f. It panics if f is NaN or
infinite.

```
func (z mut Rat) SetFrac(a Int, b Int)
```

SetFrac sets z to a/b, reduced. It panics if b is zero.

```
func (z mut Rat) SetFrac64(a int64, b int64)
```

SetFrac64 sets z to a/b, reduced. It panics if b is zero.

```
func (z mut Rat) SetInt(x Int)
```

SetInt sets z to x.

```
func (z mut Rat) SetInt64(x int64)
```

SetInt64 sets z to x.

```
func (z mut Rat) SetString(s string) bool
```

SetString sets z from s, in base 10: a fraction a/b, or a decimal
with an optional exponent, as Go reads them but narrower — no other
bases, no spaces and no underscores — and reports whether s was
readable. A decimal scale past 100000 in either direction also
fails. On failure it leaves z unchanged.

```
func (z mut Rat) SetUint64(x uint64)
```

SetUint64 sets z to x.

```
func (x Rat) Sign() int
```

Sign returns -1, 0 or 1 as x is negative, zero or positive.

```
func (x Rat) String() string
```

String returns x as "a/b", even when b is 1.

```
func (z mut Rat) Sub(x Rat, y Rat)
```

Sub sets z to x-y.
