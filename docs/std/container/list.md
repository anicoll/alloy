---
title: "Package container/list"
description: "Package list is a doubly linked list. An element is named by a handle, which"
---

# Package container/list

Package list is a doubly linked list. An element is named by a handle, which
stops working once the element is removed.

## Functions

```
func New[T any]() List[T]
```

New is an empty List.

## Types

### Element

```
type Element struct { /* unexported fields */ }
```

Element is the handle of one element of a List. It means nothing to another
List.

### List

```
type List[T any] struct { /* unexported fields */ }
```

Node 0 is the ring's head, so nothing needs a special case at the ends.

```
func (l List[T]) Back() Option[Element]
```

Back is the last element, or None when empty.

```
func (l List[T]) Front() Option[Element]
```

Front is the first element, or None when empty.

```
func (l mut List[T]) InsertAfter(v own T, mark Element) Element
```

InsertAfter adds v after mark. It panics if mark was removed.

```
func (l mut List[T]) InsertBefore(v own T, mark Element) Element
```

InsertBefore adds v before mark. It panics if mark was removed.

```
func (l List[T]) Len() int
```

Len is the number of elements.

```
func (l mut List[T]) MoveToBack(e Element)
```

MoveToBack moves e to the back; nothing if it was removed.

```
func (l mut List[T]) MoveToFront(e Element)
```

MoveToFront moves e to the front; nothing if it was removed.

```
func (l List[T]) Next(e Element) Option[Element]
```

Next is the element after e: None at the back or if e was removed.

```
func (l List[T]) Prev(e Element) Option[Element]
```

Prev is the element before e: None at the front or if e was removed.

```
func (l mut List[T]) PushBack(v own T) Element
```

PushBack adds v at the back and returns its handle.

```
func (l mut List[T]) PushFront(v own T) Element
```

PushFront adds v at the front and returns its handle.

```
func (l mut List[T]) Remove(e Element) Option[T]
```

Remove takes e out and returns its value, or None if it was removed before.

```
func (l List[T]) Value(e Element) Option[&T]
```

Value borrows what e holds, or is None if e was removed.
