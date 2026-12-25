---
title: "Package math"
description: "Package math. Operations LLVM knows are built in; the rest come from libm."
---

# Package math

Package math. Operations LLVM knows are built in; the rest come from libm.

## Constants

```
const Pi = 3.14159265358979323846264338327950288
```

Pi is the ratio of a circle's circumference to its diameter.

```
const E = 2.71828182845904523536028747135266250
```

E is the base of natural logarithms.

```
const Sqrt2 = 1.41421356237309504880168872420969808
```

Sqrt2 is the square root of 2.

```
const Ln2 = 0.693147180559945309417232121458176568
```

Ln2 is the natural logarithm of 2.

```
const MaxInt = 9223372036854775807
```

MaxInt is the largest int.

```
const MinInt = -9223372036854775808
```

MinInt is the smallest int.

```
const MaxInt32 = 2147483647
```

MaxInt32 is the largest int32.

```
const MinInt32 = -2147483648
```

MinInt32 is the smallest int32.

```
const MaxInt64 = 9223372036854775807
```

MaxInt64 is the largest int64.

```
const MinInt64 = -9223372036854775808
```

MinInt64 is the smallest int64.

```
const MaxUint32 = 4294967295
```

MaxUint32 is the largest uint32.

```
const MaxFloat64 = 1.79769313486231570814527423731704357e308
```

MaxFloat64 is the largest finite float64.

## Functions

```
func Abs(x float64) float64
```

Abs returns x without its sign.

```
func Acos(x float64) float64
```

Acos returns the arccosine of x in radians.

```
func Asin(x float64) float64
```

Asin returns the arcsine of x in radians.

```
func Atan(x float64) float64
```

Atan returns the arctangent of x in radians.

```
func Atan2(y float64, x float64) float64
```

Atan2 returns the angle of the point (x, y) in radians, using both signs to
pick the quadrant.

```
func Cbrt(x float64) float64
```

Cbrt returns the cube root of x.

```
func Ceil(x float64) float64
```

Ceil rounds x up to a whole number.

```
func Cos(x float64) float64
```

Cos returns the cosine of x, which is in radians.

```
func Exp(x float64) float64
```

Exp returns e raised to x.

```
func FMA(a float64, b float64, c float64) float64
```

FMA returns a*b+c, rounding only once.

```
func Floor(x float64) float64
```

Floor rounds x down to a whole number.

```
func Hypot(x float64, y float64) float64
```

Hypot returns the square root of x*x+y*y without needless overflow.

```
func Inf(sign int) float64
```

Inf returns positive infinity if sign >= 0, else negative infinity.

```
func IsInf(x float64, sign int) bool
```

IsInf reports whether x is an infinity: positive if sign > 0, negative if
sign < 0, either if sign is 0.

```
func IsNaN(x float64) bool
```

IsNaN reports whether x is not a number.

```
func Log(x float64) float64
```

Log returns the natural logarithm of x.

```
func Log10(x float64) float64
```

Log10 returns the base 10 logarithm of x.

```
func Log2(x float64) float64
```

Log2 returns the base 2 logarithm of x.

```
func Max(a float64, b float64) float64
```

As in Go, an infinity of the wanted sign wins over NaN.

```
func Min(a float64, b float64) float64
```

Min returns the smaller of a and b; NaN if either is NaN, unless one is
negative infinity.

```
func Mod(x float64, y float64) float64
```

Mod returns the remainder of x/y, with the sign of x.

```
func NaN() float64
```

NaN returns a value that is not a number.

```
func Pow(x float64, y float64) float64
```

Pow returns x raised to y.

```
func Round(x float64) float64
```

Round rounds x to the nearest whole number, halves away from zero.

```
func Sin(x float64) float64
```

Sin returns the sine of x, which is in radians.

```
func Sqrt(x float64) float64
```

Sqrt returns the square root of x.

```
func Tan(x float64) float64
```

Tan returns the tangent of x, which is in radians.

```
func Trunc(x float64) float64
```

Trunc drops the fraction of x, rounding toward zero.
