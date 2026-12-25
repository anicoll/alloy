---
title: "Package container/set"
description: "Package set is a set of comparable values, listed in the order added."
---

# Package container/set

Package set is a set of comparable values, listed in the order added.

## Functions

```
func New[T comparable]() Set[T]
```

New is an empty Set.

```
func Of[T comparable](items ...T) Set[T]
```

Of is a Set of clones of the items.

## Types

### Set

```
type Set[T comparable] struct { /* unexported fields */ }
```

Set is a set, made by New or Of.

```
func (s mut Set[T]) Add(v own T) bool
```

Add reports whether v was new.

```
func (s Set[T]) Difference(t Set[T]) Set[T]
```

Difference is a new set of the values of s that are not in t.

```
func (s Set[T]) Has(v T) bool
```

Has reports whether v is in the set.

```
func (s Set[T]) Intersect(t Set[T]) Set[T]
```

Intersect is a new set of the values of s that are in t.

```
func (s Set[T]) Items() []T
```

Items is a new list of clones of the values, in the order added.

```
func (s Set[T]) Len() int
```

Len is the number of values.

```
func (s mut Set[T]) Remove(v T) bool
```

Remove reports whether v was there.

```
func (s Set[T]) SubsetOf(t Set[T]) bool
```

SubsetOf reports whether every value of s is in t.

```
func (s Set[T]) Union(t Set[T]) Set[T]
```

Union is a new set of the values in either.
