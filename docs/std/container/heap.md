---
title: "Package container/heap"
description: "Package heap is a priority queue: Pop returns the element that less puts"
---

# Package container/heap

Package heap is a priority queue: Pop returns the element that less puts
first.


```go
q := heap.New(func(a Job, b Job) bool { return a.due < b.due })
small := heap.Ordered[int]()
```

## Functions

```
func New[T any](less own func(T, T) bool) Heap[T]
```

New is an empty Heap ordered by less.

```
func Ordered[T ordered]() Heap[T]
```

Ordered is a heap whose smallest element comes first.

## Types

### Heap

```
type Heap[T any] struct { /* unexported fields */ }
```

Heap is a priority queue, made by New or Ordered.

```
func (h Heap[T]) Len() int
```

Len is the number of elements.

```
func (h Heap[T]) Peek() Option[&T]
```

Peek borrows the element Pop would return, or is None when empty.

```
func (h mut Heap[T]) Pop() Option[T]
```

Pop takes the first element by less, or is None when empty.

```
func (h mut Heap[T]) Push(v own T)
```

Push adds v.
