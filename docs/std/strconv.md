---
title: "Package strconv"
description: "Package strconv converts between strings and numbers."
---

# Package strconv

Package strconv converts between strings and numbers.

## Functions

```
func Atoi(s string) Result[int]
```

Atoi parses a decimal whole number.

```
func FormatBool(b bool) string
```

FormatBool returns "true" or "false".

```
func FormatFloat(v float64, format byte, prec int, bits int) string
```

FormatFloat formats v as Go does: format is 'f', 'e' or 'g' and friends,
prec the number of digits (-1 for the fewest that read back the same), bits
32 or 64. It panics if prec is over a million.

```
func FormatInt(i int, base int) string
```

FormatInt formats i in the given base.

```
func FormatUint(i uint, base int) string
```

FormatUint formats i in the given base.

```
func Itoa(i int) string
```

Itoa formats i in decimal.

```
func ParseBool(s string) Result[bool]
```

ParseBool accepts 1, t, T, true, TRUE, True and 0, f, F, false, FALSE,
False.

```
func ParseFloat(s string, bits int) Result[float64]
```

ParseFloat parses a floating point number of 32 or 64 bits.

```
func ParseInt(s string, base int, bits int) Result[int]
```

ParseInt parses a whole number in the given base (0 takes it from the
prefix) that fits in bits bits.

```
func Quote(s string) string
```

Quote returns s as a double-quoted literal with escapes.
