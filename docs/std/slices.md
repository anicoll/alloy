---
title: "Package slices"
description: "Package slices works on lists of any element. Lists also have sort, reverse,"
---

# Package slices

Package slices works on lists of any element. Lists also have sort, reverse,
contains, index, map, filter and fold as methods.

## Functions

```
func BinarySearch[T ordered](xs []T, x T) (int, bool)
```

BinarySearch returns where x is, or would be, and whether it is there.

```
func BinarySearchFunc[T any, U any](xs []T, target U, cmp func(T, U) int) (int, bool)
```

BinarySearchFunc is BinarySearch in a list ordered by cmp, which says
whether an element is before (negative), at (0) or after the target.

```
func Clone[T any](xs []T) []T
```

Clone is a new list with clones of the elements.

```
func Compact[T comparable](xs mut []T)
```

Compact drops elements equal to the one before them.

```
func Concat[T any](lists ...[]T) []T
```

Concat is a new list with clones of the elements of every list in turn.

```
func Contains[T comparable](xs []T, v T) bool
```

Contains reports whether v is in xs.

```
func ContainsFunc[T any](xs []T, f func(T) bool) bool
```

ContainsFunc reports whether f accepts any element.

```
func Equal[T comparable](a []T, b []T) bool
```

Equal reports whether a and b have equal elements in the same order.

```
func Index[T comparable](xs []T, v T) int
```

Index is where v first is, or -1.

```
func IndexFunc[T any](xs []T, f func(T) bool) int
```

IndexFunc is where the first element that f accepts is, or -1.

```
func IsSorted[T ordered](xs []T) bool
```

IsSorted reports whether no element is less than the one before it.

```
func Max[T ordered](xs []T) T
```

Max is a clone of the largest element, or a NaN if there is one. It panics on an
empty list.

```
func MaxFunc[T any](xs []T, cmp func(T, T) int) Option[&T]
```

MaxFunc borrows the first of the largest elements, or is None for an empty
list.

```
func Min[T ordered](xs []T) T
```

Min is a clone of the smallest element, or a NaN if there is one. It panics on an
empty list.

```
func MinFunc[T any](xs []T, cmp func(T, T) int) Option[&T]
```

MinFunc borrows the first of the smallest elements, or is None for an empty
list.

```
func Reverse[T any](xs mut []T)
```

Reverse reverses a list in place.

```
func Sort[T ordered](xs mut []T)
```

Sort sorts a list in place, NaNs first.

```
func SortFunc[T any](xs mut []T, cmp func(T, T) int)
```

SortFunc sorts by cmp, which is negative, zero or positive as a is before,
with or after b.

```
func SortStableFunc[T any](xs mut []T, cmp func(T, T) int)
```

SortStableFunc keeps equal elements in their order.

```
func Sorted[T ordered](xs own []T) []T
```

Sorted sorts a list it is given and hands it back, as in
slices.Sorted(maps.Keys(m)).
