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

The arithmetic methods return their result and change no operand, as
in sum = sum.Add(x), and z := x.Mul(x) squares x. Go writes into the
receiver to reuse its memory; here each result has memory of its own.
Only the Set methods and Float's Copy change the receiver.

Division by zero, a negative exponent, a non-positive modulus and the
other damaged inputs panic, as in Go. ParseInt, ParseRat and
ParseFloat return an Err for text they can't read.

Int, Rat and Float are here. Rat's Num and Denom return
copies, so a caller can change them without touching the Rat.
Float is fixed-precision floating point with Go's six rounding
modes and accuracy reporting. The result of x.Add(y), Sub, Mul or
Quo has the larger precision of x and y and the rounding mode of x.
AddRound, SubRound, MulRound and QuoRound take both instead.
Arithmetic is schoolbook,
which is fast enough for a 2048-bit modular exponentiation, and the
loops are variable-time: that is fine for public-key work with a
given key, but prime generation and any future private-key work must
be thought about before it is trusted with secrets.

## Constants

```
const Below Accuracy = -1
```

Below reports a result below the exact value.

```
const Exact Accuracy = 0
```

Exact reports a result equal to the exact value.

```
const Above Accuracy = 1
```

Above reports a result above the exact value.

```
const MaxExp int = 2147483647
```

MaxExp is the largest supported Float exponent, as in Go.

```
const MinExp int = -2147483648
```

MinExp is the smallest supported Float exponent, as in Go.

## Functions

```
func NewFloat(x float64) Float
```

NewFloat returns x with precision 53, as in Go.

```
func NewInt(x int64) Int
```

NewInt returns x.

```
func NewRat(a int64, b int64) Rat
```

NewRat returns a/b, reduced. It panics if b is zero.

```
func NewUint64(x uint64) Int
```

NewUint64 returns x.

```
func ParseFloat(s string, base int, prec int, mode RoundingMode) Result[Float]
```

ParseFloat reads s in base (0, 2, 8, 10 or 16) and rounds it once to
prec bits under mode, as Go's ParseFloat does; a prec of 0 is 64 bits.
In base 0 a 0x, 0b or 0o prefix picks the base and '_' may separate
digits. "Inf" and "inf", with an optional sign, are infinities. It
returns Err for any other base and for text it can't read, and panics
if prec < 0.

```
func ParseInt(s string, base int) Result[Int]
```

ParseInt reads s in base (0 takes the base from a 0x, 0b, 0o or
leading 0 prefix, as strconv does), with an optional sign, and
returns it. It returns Err for an empty string, a bad digit or a base
outside 2 to 36.

```
func ParseRat(s string) Result[Rat]
```

ParseRat reads s in base 10: a fraction a/b, or a decimal with an
optional exponent, as Go's Rat.SetString reads them but narrower: no
other bases, no spaces and no underscores. It returns Err for other
text, for a zero denominator, and for a decimal scale past 100000 in
either direction.

```
func ProbablyPrime(n Int, r mut rand.Rand, rounds int) bool
```

ProbablyPrime reports whether n is prime, as Go's does. After trial
division by the primes to 97 it runs a Miller-Rabin test to base 2,
then rounds more with bases drawn from r, then a Lucas test. The two
fixed tests make the answer exact below 2^64, even with no rounds;
above that, a composite passes each round with probability at most
1/4. It is not constant-time, and it panics if rounds < 0.

## Types

### Accuracy

```
type Accuracy int
```

Accuracy describes the rounding error of the most recent operation that
generated a Float, relative to the exact result.

```
func (a Accuracy) String() string
```

String returns "Below", "Exact" or "Above".

### Float

```
type Float struct { /* unexported fields */ }
```

Float is a fixed-precision floating-point number:
sign x mantissa x 2**exp, with 0.5 <= mantissa < 1.0 for finite values.
The mantissa is held as exactly prec bits in limbs (top bit set) when
finite and nonzero, so the value is mag * 2**(exp - prec). Zero keeps
its sign (+0, -0); infinities keep theirs. The zero value is ready to
use: precision 0, mode ToNearestEven, value +0.

```
func (x Float) Abs() Float
```

Abs returns |x|, with x's precision and mode, and Acc Exact.

```
func (x Float) Acc() Accuracy
```

Acc returns the accuracy of the most recent operation that
generated x.

```
func (x Float) Add(y Float) Float
```

Add returns x+y, with the larger precision of x and y and the
rounding mode of x; AddRound takes others. The result's Acc reports
the rounding. It panics on addition of infinities with opposite signs,
as in Go.

```
func (x Float) AddRound(y Float, prec int, mode RoundingMode) Float
```

AddRound is Add rounded once to prec bits under mode. A prec of 0 is
the larger precision of x and y. It panics if prec < 0.

```
func (x Float) AppendText(b []byte) []byte
```

AppendText appends x in 'g' format at precision -1 to b, as in Go,
and returns the extended slice.

```
func (x Float) Cmp(y Float) int
```

Cmp reports -1, 0 or 1 as x is less than, equal to or greater
than y.

```
func (z mut Float) Copy(x Float)
```

Copy sets z to a full copy of x, including precision, mode and
accuracy.

```
func (x Float) Float32() (float32, Accuracy)
```

Float32 returns the float32 value nearest to x, rounded to
nearest even, and the accuracy of the conversion, as in Go.

```
func (x Float) Float64() (float64, Accuracy)
```

Float64 returns the float64 value nearest to x, rounded to
nearest even, and the accuracy of the conversion, as in Go.

```
func (x Float) Int64() (int64, Accuracy)
```

Int64 returns the truncated value of x as an int64, and the
accuracy of that conversion, as in Go.

```
func (x Float) IsInf() bool
```

IsInf reports whether x is infinite.

```
func (x Float) IsInt() bool
```

IsInt reports whether x is an integer.

```
func (x Float) MantExp() (Float, int)
```

MantExp returns the mantissa of x in [0.5, 1.0) and the exponent
exp such that x = mant * 2**exp, as in Go. The mantissa is a copy
of x with its exponent set to 0.

```
func (x Float) MinPrec() int
```

MinPrec returns the minimum precision required to represent x
exactly: 0 for zero or infinity.

```
func (x Float) Mode() RoundingMode
```

Mode returns the rounding mode of x.

```
func (x Float) Mul(y Float) Float
```

Mul returns x*y, with precision, mode and Acc as for Add. It panics
on multiplication of zero with infinity, as in Go.

```
func (x Float) MulRound(y Float, prec int, mode RoundingMode) Float
```

MulRound is Mul rounded as AddRound is.

```
func (x Float) Neg() Float
```

Neg returns -x, with x's precision and mode, and Acc Exact.

```
func (x Float) Prec() int
```

Prec returns the mantissa precision of x in bits. It may be 0 for
zero or infinity values.

```
func (x Float) Quo(y Float) Float
```

Quo returns x/y, with precision, mode and Acc as for Add. Division by
zero yields an infinity, as in Go; it panics on zero by zero or
infinity by infinity.

```
func (x Float) QuoRound(y Float, prec int, mode RoundingMode) Float
```

QuoRound is Quo rounded as AddRound is.

```
func (z mut Float) Set(x Float)
```

Set sets z to x, rounding to z's precision under z's mode if that
precision is smaller than x's, or adopting x's precision if z's is 0.
The mode is unchanged. The accuracy is Exact unless x was rounded,
and then reports the rounding.

```
func (z mut Float) SetFloat64(x float64)
```

SetFloat64 sets z to x. If z.prec is 0, it becomes 53.
It panics on NaN, as in Go.

```
func (z mut Float) SetInf(neg bool)
```

SetInf sets z to +Inf if neg is false, -Inf if neg is true.

```
func (z mut Float) SetInt(x Int)
```

SetInt sets z to x. If z.prec is 0, it becomes max(x.BitLen(), 64).

```
func (z mut Float) SetInt64(x int64)
```

SetInt64 sets z to x. If z.prec is 0, it becomes 64.

```
func (z mut Float) SetMantExp(mant Float, exp int)
```

SetMantExp sets z to mant * 2**exp, as in Go: it copies mant,
then shifts the exponent. An exponent outside MinExp..MaxExp
yields an infinity or a signed zero, as in Go.

```
func (z mut Float) SetMode(mode RoundingMode)
```

SetMode sets z's rounding mode and resets its accuracy to Exact.

```
func (z mut Float) SetPrec(prec int)
```

SetPrec sets z's precision to prec, rounding if the mantissa cannot
be represented in prec bits; Acc reports the rounding. SetPrec(0)
maps every finite value to ±0; infinities are unchanged. Unlike Go's,
it does not return z. It panics if prec < 0.

```
func (z mut Float) SetUint64(x uint64)
```

SetUint64 sets z to x. If z.prec is 0, it becomes 64.

```
func (x Float) Sign() int
```

Sign returns -1, 0 or 1 as x is negative, zero or positive.
Infinities return ±1; signed zero returns 0.

```
func (x Float) Signbit() bool
```

Signbit reports whether x is negative, including -0 and -Inf.

```
func (x Float) String() string
```

String returns x like Text('g', 10), as in Go.

```
func (x Float) Sub(y Float) Float
```

Sub returns x-y, with precision, mode and Acc as for Add. It panics
on subtraction of infinities with equal signs, as in Go.

```
func (x Float) SubRound(y Float, prec int, mode RoundingMode) Float
```

SubRound is Sub rounded as AddRound is.

```
func (x Float) Text(format byte, prec int) string
```

Text returns x in format 'b', 'e', 'f', 'g' or 'x'. For 'e',
'f' and 'g', prec is the number of digits after the decimal
point, or of significant digits for 'g'; prec == -1 gives the
shortest representation that round-trips at x's precision. For
'x', prec is the number of hexadecimal digits after the point,
or -1 for the fewest needed. For 'b', prec is ignored: the
mantissa is printed as a decimal integer in x.prec bits, as in
Go. It panics for any other format, or for prec < -1.

```
func (x Float) Uint64() (uint64, Accuracy)
```

Uint64 returns the truncated value of x as a uint64, and the
accuracy of that conversion, as in Go.

### Int

```
type Int struct { /* unexported fields */ }
```

Int is an arbitrary-precision integer.

```
func (x Int) Abs() Int
```

Abs returns |x|.

```
func (x Int) Add(y Int) Int
```

Add returns x+y.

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
func (x Int) Div(y Int) Int
```

Div returns the quotient of x/y in Euclidean division: the remainder
x.Mod(y) is never negative. It panics if y is zero.

```
func (x Int) DivMod(y Int) (Int, Int)
```

DivMod returns x.Div(y) and x.Mod(y) from one division. It panics if
y is zero.

```
func (x Int) Exp(n Int) Int
```

Exp returns x^n, with 0^0 = 1. It panics if n is negative.

```
func (x Int) ExpMod(n Int, m Int) Int
```

ExpMod returns x^n mod m, in [0, m). It panics if n is negative, or if
m is not positive.

```
func (x Int) GCD(y Int) Int
```

GCD returns the greatest common divisor of x and y, never negative.

```
func (x Int) Int64() (int64, bool)
```

Int64 returns x as an int64, and whether it fits.

```
func (x Int) IsZero() bool
```

IsZero reports whether x is zero.

```
func (x Int) Mod(y Int) Int
```

Mod returns x - x.Div(y)*y, always in [0, |y|). It panics if y is zero.

```
func (x Int) ModInverse(m Int) Option[Int]
```

ModInverse returns x^-1 mod m, in [0, m), or None if no inverse
exists. It panics if m <= 0.

```
func (x Int) Mul(y Int) Int
```

Mul returns x*y.

```
func (x Int) Neg() Int
```

Neg returns -x.

```
func (x Int) Quo(y Int) Int
```

Quo returns x/y, truncated toward zero, as in Go. It panics if y is zero.

```
func (x Int) QuoRem(y Int) (Int, Int)
```

QuoRem returns x.Quo(y) and x.Rem(y) from one division. It panics if
y is zero.

```
func (x Int) Rem(y Int) Int
```

Rem returns x - x.Quo(y)*y, with the sign of x. It panics if y is zero.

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
func (x Int) Sub(y Int) Int
```

Sub returns x-y.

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
func (x Rat) Abs() Rat
```

Abs returns |x|.

```
func (x Rat) Add(y Rat) Rat
```

Add returns x+y.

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
func (x Rat) Inv() Rat
```

Inv returns 1/x. It panics if x is zero.

```
func (x Rat) IsInt() bool
```

IsInt reports whether x is a whole number.

```
func (x Rat) Mul(y Rat) Rat
```

Mul returns x*y.

```
func (x Rat) Neg() Rat
```

Neg returns -x.

```
func (x Rat) Num() Int
```

Num returns the numerator of x, as a copy that may be changed freely.

```
func (x Rat) Quo(y Rat) Rat
```

Quo returns x/y. It panics if y is zero.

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
func (x Rat) Sub(y Rat) Rat
```

Sub returns x-y.

### RoundingMode

```
type RoundingMode enum {
	ToNearestEven
	ToNearestAway
	ToZero
	AwayFromZero
	ToNegativeInf
	ToPositiveInf
}
```

RoundingMode determines how a Float value is rounded to its precision.
The zero value is ToNearestEven.
