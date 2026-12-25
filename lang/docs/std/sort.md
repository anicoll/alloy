---
title: "Package sort"
description: "Package sort. Lists also have sort() and sort_by(less)."
---

# Package sort

Package sort. Lists also have sort() and sort_by(less).

## Functions

```
func By[T any](xs mut []T, less func(T, T) bool)
```

By sorts xs in the order given by less. The order of equal elements is not
kept.

```
func Float64s(xs mut []float64)
```

Float64s sorts xs in ascending order.

```
func Ints(xs mut []int)
```

Ints sorts xs in ascending order.

```
func IsSorted[T ordered](xs []T) bool
```

IsSorted reports whether xs is in ascending order.

```
func Search[T ordered](xs []T, x T) int
```

Search returns where x is or would be inserted in the sorted list.

```
func Strings(xs mut []string)
```

Strings sorts xs in ascending byte order.
