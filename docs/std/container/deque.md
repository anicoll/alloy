---
title: "Package container/deque"
description: "Package deque is a queue open at both ends, kept in a ring."
---

# Package container/deque

Package deque is a queue open at both ends, kept in a ring.

## Functions

```
func New[T any]() Deque[T]
```

New is an empty Deque.

## Types

### Deque

```
type Deque[T any] struct { /* unexported fields */ }
```

Deque takes and gives values at both ends in constant time (amortised).

```
func (d Deque[T]) At(i int) Option[&T]
```

At borrows the i-th element from the front, or is None if there is none.

```
func (d Deque[T]) Back() Option[&T]
```

Back borrows the back element, or is None when empty.

```
func (d Deque[T]) Front() Option[&T]
```

Front borrows the front element, or is None when empty.

```
func (d Deque[T]) Len() int
```

Len is the number of elements.

```
func (d mut Deque[T]) PopBack() Option[T]
```

PopBack takes the back element, or is None when empty.

```
func (d mut Deque[T]) PopFront() Option[T]
```

PopFront takes the front element, or is None when empty.

```
func (d mut Deque[T]) PushBack(v own T)
```

PushBack adds v at the back.

```
func (d mut Deque[T]) PushFront(v own T)
```

PushFront adds v at the front.
