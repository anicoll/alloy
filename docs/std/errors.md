---
title: "Package errors"
description: "Package errors."
---

# Package errors

Package errors.

## Functions

```
func Is(e error, target error) bool
```

Is reports whether two errors have the same message.

```
func New(msg string) error
```

New returns an error with the given message.

```
func Wrap(e error, msg string) error
```

Wrap puts context in front of an error's text. What it is stays the same.
