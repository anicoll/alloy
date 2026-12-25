---
title: "Package unicode"
description: "Package unicode classifies runes. Draft 0 knows ASCII, Latin-1 and all white"
---

# Package unicode

Package unicode classifies runes. Draft 0 knows ASCII, Latin-1 and all white
space as Go does; of other letters only the Greek from U+0386 to U+03CE and
the Cyrillic from U+0400 to U+045F. Punctuation is ASCII only.

## Functions

```
func IsDigit(r rune) bool
```

IsDigit reports whether r is a decimal digit.

```
func IsLetter(r rune) bool
```

IsLetter reports whether r is a letter.

```
func IsLower(r rune) bool
```

IsLower reports whether r is a lower case letter.

```
func IsPunct(r rune) bool
```

IsPunct reports whether r is punctuation.

```
func IsSpace(r rune) bool
```

IsSpace reports whether r is white space.

```
func IsUpper(r rune) bool
```

IsUpper reports whether r is an upper case letter.

```
func ToLower(r rune) rune
```

ToLower returns r in lower case.

```
func ToUpper(r rune) rune
```

ToUpper returns r in upper case.
