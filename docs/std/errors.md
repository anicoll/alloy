---
title: "Package errors"
description: "Package errors says what sort of failure an error is, whatever its type."
---

# Package errors

Package errors says what sort of failure an error is, whatever its type.

## Functions

```
func Has[T any](e error) bool
```

Has reports whether an error is a T, as if _ T := e does, for use inside a
longer condition. This one is a trial.

```
func Is(e error, kind Kind) bool
```

Is reports whether an error is of a kind.

```
func New(msg string) error
```

New returns an error with the given message.

```
func NewOf(kind Kind, msg string) error
```

NewOf returns an error with the given kind and message.

```
func Of(e error) Kind
```

Of is the kind of an error: what its type's method Kind() errors.Kind says,
and Other without one.

```
func Wrap(e error, msg string) error
```

Wrap puts context in front of an error's text. What it is stays the same.

## Types

### Kind

```
type Kind enum {
	Other
	NotFound
	Denied
	Exists
	Timeout
	Cancelled
	Closed
	TooLarge
	EOF
}
```

Kind is what sort of failure an error is.
