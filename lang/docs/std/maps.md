---
title: "Package maps"
description: "Package maps works on maps of any types. Keys come in the order they were"
---

# Package maps

Package maps works on maps of any types. Keys come in the order they were
added; slices.Sorted(maps.Keys(m)) sorts them.

## Functions

```
func Clone[K comparable, V any](m map[K]V) map[K]V
```

Clone is a copy of m with clones of its keys and values.

```
func Copy[K comparable, V any](dst mut map[K]V, src map[K]V)
```

Copy adds every entry of src to dst, replacing what dst had.

```
func DeleteFunc[K comparable, V any](m mut map[K]V, del func(K, V) bool)
```

DeleteFunc removes the entries for which del returns true.

```
func Equal[K comparable, V comparable](a map[K]V, b map[K]V) bool
```

Equal reports whether a and b have the same keys with equal values.

```
func Keys[K comparable, V any](m map[K]V) []K
```

Keys is a new list of clones of the keys, in the order they were added.

```
func Values[K comparable, V any](m map[K]V) []V
```

Values is a new list of clones of the values, in the order of their keys.
