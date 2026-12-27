---
title: "Package prelude"
description: "The prelude is what every file has without an import: the built-in functions"
---

# Package prelude

The prelude is what every file has without an import: the built-in functions
and the methods of lists, strings, maps, options and results.

## Functions

```
func append(xs []T, more ...T) []T
```

append adds values to a list, which it takes over and gives back: xs = append(xs, v).

```
func box(v T) *T
```

box moves a value to the heap.

```
func cap(x) int
```

cap is how many elements a list or channel holds without growing.

```
func close(ch chan T)
```

close ends a channel: receivers get what is left and then None.

```
func copy(dst mut []T, src []T) int
```

copy copies as many elements as fit and returns how many.

```
func delete(m mut map[K]V, key K)
```

delete removes a key from a map.

```
func len(x) int
```

len is the length of a string (in bytes), list, array, map or channel.

```
func make(T, size ...int) T
```

make creates a list, map or channel: make([]T, n), make(map[K]V), make(chan T, n).

```
func max(a, b T, more ...T) T
```

max is the greatest of its arguments.

```
func min(a, b T, more ...T) T
```

min is the least of its arguments.

```
func move(v T) T
```

move gives a value away explicitly.

```
func panic(msg string)
```

panic stops the program with a message and a stack trace.

```
func replace(place mut T, v T) T
```

replace puts v in a place and returns what was there.

```
func swap(a mut T, b mut T)
```

swap exchanges two places.

```
func atomic(v int) Atomic
```

atomic returns a new counter starting at v that tasks can share.

```
func cancelled() bool
```

cancelled reports whether the current task's scope has been cancelled.

```
func gen[T any](body own func(func(own T) bool)) Gen[T]
```

gen makes a generator from body, which calls yield once per value. yield
returns false when the consumer is gone, and body must then return.


```go
for v := range gen(own func(yield func(own int) bool) { _ = yield(1) }) { }
```

```
func mutex[T any](v own T) Mutex[T]
```

mutex puts v behind a lock that tasks can share; reach it with with.

```
func parallel[T any, U any](items []T, f func(T) U) []U
```

parallel applies f to every item on all CPUs and returns the results in
order. Workers take small chunks from a shared counter, so uneven items
still balance, and write straight into the result's storage.

```
func parallel_mut[T any](xs mut []T, f func(mut T))
```

parallel_mut calls f on every element of xs, on all CPUs.

```
func shared[T any](v own T) Shared[T]
```

shared puts v on the heap with a reference count, so several owners can read
it.

## Types

### Atomic

```
type Atomic struct {
	p rawptr[int]
}
```

Atomic is an int that tasks may read and change at the same time.

```
func (a Atomic) add(n int) int
```

add returns the new value.

```
func (a Atomic) cas(old int, new int) bool
```

cas sets the value to new if it is old, and reports whether it did.

```
func (a Atomic) load() int
```

load reads the value.

```
func (a Atomic) store(v int)
```

store sets the value.

### Chan

```
type Chan[T any] struct {
	h rawptr[byte]
}
```

Chan is a channel, written chan T: tasks pass values through it.

```
func (c Chan[T]) clone() Chan[T]
```

clone gives another handle on the same channel.

```
func (c Chan[T]) close()
```

close ends the channel: receivers get what is left and then None. Closing
twice panics.

```
func (c Chan[T]) len() int
```

len is the number of values waiting in the channel.

```
func (c Chan[T]) recv() Option[T]
```

recv yields None once the channel is closed and empty.

```
func (c Chan[T]) send(v own T)
```

send moves v into the channel. In a cancelled scope it gives up and drops v.

### Gen

```
type Gen[T any] struct {
	p rawptr[__GenBox[T]]
}
```

Gen is a generator: a function that yields values one at a time, as each is
asked for with next.

```
func (g mut Gen[T]) next() Option[T]
```

next runs the body to its next yield. None means it has returned.

### Map

```
type Map[K comparable, V any] struct {
	table rawptr[uint32]
	ents rawptr[__Entry[K, V]]
	mask uint64
	n int
	cap int
	ones uint64
}
```

Map is a hash map, written map[K]V.

```
func (m mut Map[K, V]) clear()
```

clear removes every entry.

```
func (m Map[K, V]) clone() Map[K, V]
```

clone returns a copy with its own keys and values.

```
func (m Map[K, V]) get(k K) Option[&V]
```

get borrows the value of k, or returns None.

```
func (m mut Map[K, V]) get_mut(k K) Option[&mut V]
```

get_mut borrows the value of k for changing it, or returns None.

```
func (m Map[K, V]) get_or(k K, d own V) V
```

get_or returns a copy of the value of k, or d.

```
func (m Map[K, V]) has(k K) bool
```

has reports whether k is in the map.

```
func (m mut Map[K, V]) insert(k own K, v own V)
```

insert sets the value of k, replacing and dropping any old one.

```
func (m Map[K, V]) keys() []K
```

keys returns a copy of the keys, in the order a loop over the map visits
them.

```
func (m Map[K, V]) len() int
```

len is the number of entries.

```
func (m mut Map[K, V]) remove(k K) Option[V]
```

remove takes k out. The last entry moves into its place.

```
func (m mut Map[K, V]) reserve(n int)
```

reserve makes room for n entries in all, so that adding them moves nothing.

```
func (m Map[K, V]) values() []V
```

values returns a copy of the values, in the same order as keys.

### Mutex

```
type Mutex[T any] struct {
	p rawptr[__MutexBox[T]]
}
```

Mutex is a value behind a lock, which any number of tasks may use.

```
func (m Mutex[T]) get() T
```

get returns a copy of the value.

```
func (m Mutex[T]) set(v own T)
```

set replaces the value. The old one is dropped after the lock is released.

```
func [T any, U __owned] (m Mutex[T]) with(f func(mut T) U) U
```

with runs f while holding the lock and returns what f does, if anything.
After a panic in f that an http.Server contained, using the Mutex panics.

### Option

```
type Option[T any] enum {
	None
	Some(T)
}
```

Option is a value that may be missing: None or Some(v).

```
func [T any, U any] (o own Option[T]) and_then(f func(T) Option[U]) Option[U]
```

and_then passes the value to f, which may itself return None.

```
func [T any] (o own Option[&T]) cloned() Option[T]
```

cloned turns a borrow of a value into a copy of it: xs.last().cloned().

```
func (o own Option[T]) expect(msg string) T
```

expect returns the value, and panics with msg on None.

```
func (o own Option[T]) getOrElse(d own T) T
```

getOrElse returns the value, or d on None.

```
func (o Option[T]) is_none() bool
```

is_none reports whether there is no value.

```
func (o Option[T]) is_some() bool
```

is_some reports whether there is a value.

```
func [T any, U any] (o own Option[T]) map(f func(T) U) Option[U]
```

map applies f to the value, if there is one.

```
func (o own Option[T]) ok_or(msg string) Result[T]
```

ok_or turns Some into Ok and None into an error with the message msg.

```
func (o own Option[T]) or(d own T) T
```

or returns the value, or d on None.

```
func (o own Option[T]) or_else(f func() T) T
```

or_else returns the value, or the result of f on None.

```
func (o mut Option[T]) take() Option[T]
```

take returns the value and leaves None behind.

```
func (o own Option[T]) unwrap() T
```

unwrap returns the value, and panics on None.

### Result

```
type Result[T any] enum {
	Ok(T)
	Err(error)
}
```

Result is the outcome of something that can fail: Ok(v) or Err(e).

```
func [T any, U any] (r own Result[T]) and_then(f func(T) Result[U]) Result[U]
```

and_then passes the value to f, which may fail in turn; an error is passed
on.

```
func (r own Result[T]) context(msg string) Result[T]
```

context puts msg in front of the error's message.

```
func (r own Result[T]) expect(msg string) T
```

expect returns the value, and panics with msg and the error on Err.

```
func (r own Result[T]) getOrElse(d own T) T
```

getOrElse returns the value, or d on an error.

```
func (r Result[T]) is_err() bool
```

is_err reports whether it failed.

```
func (r Result[T]) is_ok() bool
```

is_ok reports whether it succeeded.

```
func [T any, U any] (r own Result[T]) map(f func(T) U) Result[U]
```

map applies f to the value; an error is passed on.

```
func (r own Result[T]) map_err(f func(error) error) Result[T]
```

map_err applies f to the error; a value is passed on.

```
func (r own Result[T]) ok() Option[T]
```

ok returns the value as an Option, dropping the error.

```
func (r own Result[T]) or(d own T) T
```

or returns the value, or d on an error.

```
func (r own Result[T]) recover(f func(error) T) Result[T]
```

recover turns an error into a value using f.

```
func (r own Result[T]) unwrap() T
```

unwrap returns the value, and panics with the error's message on Err.

### Shared

```
type Shared[T any] struct {
	p rawptr[__SharedBox[T]]
}
```

Shared is a read-only value with several owners, freed when the last one is
dropped.

```
func (s Shared[T]) clone() Shared[T]
```

clone gives another owner of the same value.

```
func (s Shared[T]) get() &T
```

get borrows the value.

```
func (s Shared[T]) same(other Shared[T]) bool
```

same reports whether both are owners of one value.

### Task

```
type Task[T any] struct {
	h rawptr[byte]
}
```

Task is a running go call with a result.

```
func (t Task[T]) wait() T
```

wait blocks until the task is done and returns its result. A second wait
panics.

### error

```
type error struct {
	body *__ErrorBody
}
```

error is a failure: a text, or a value of any type with a method
Error() string, and the context added on the way. It is one pointer, so that
a Result is as small as its value allows.

```
func (e error) Error() string
```

Error is message.

```
func (e own error) context(msg string) error
```

context puts msg in front of the error's text. What it is stays the same.

```
func (e error) message() string
```

message is the text of the error, with its context in front.

## Methods on []Result

```
func [T any] (s own []Result[T]) all_ok() Result[[]T]
```

all_ok returns every value, or the first error.

```
func [T any] (s own []Result[T]) partition() ([]T, []error)
```

partition moves the values and the errors out into two lists, keeping order.

## Methods on []T

```
func [T any] (s []T) all(f func(T) bool) bool
```

all reports whether pred holds for every element.

```
func [T any] (s []T) any(f func(T) bool) bool
```

any reports whether pred holds for some element.

```
func [T any] (s mut []T) append(v own T)
```

append adds v at the end.

```
func [T __copy] (xs mut []T) chunks_mut(n int) __Chunks[T, &mut T]
```

chunks_mut lends xs as windows of n elements, the last one maybe shorter,
that can be changed at the same time.

```
func [T any] (s mut []T) clear()
```

clear drops every element and keeps the capacity.

```
func [T comparable] (s []T) contains(v T) bool
```

contains reports whether some element equals v.

```
func [T any] (s []T) each(f func(T))
```

each calls f with every element in order.

```
func [T any] (s mut []T) extend(xs []T)
```

extend appends a copy of every element of xs.

```
func [T any] (s []T) filter(pred func(T) bool) []T
```

filter returns a new list with copies of the elements for which pred holds.

```
func [T any] (s []T) first() Option[&T]
```

first borrows the first element, or returns None.

```
func [T any, U any] (s []T) fold(init own U, f func(U, T) U) U
```

fold combines the elements into one value, starting from init.

```
func [T any] (s []T) get(i int) Option[&T]
```

get borrows element i, or returns None if i is out of range.

```
func [T comparable] (s []T) index(v T) Option[int]
```

index is the position of the first element equal to v.

```
func [T any] (s mut []T) insert(i int, v own T)
```

insert puts v at position i, moving later elements up. It panics if i is out
of range.

```
func [T any] (s []T) last() Option[&T]
```

last borrows the last element, or returns None.

```
func [T any, U any] (s []T) map(f func(T) U) []U
```

map returns a new list of f applied to every element.

```
func [T any] (s mut []T) pop() Option[T]
```

pop removes and returns the last element, or returns None.

```
func [T any] (s mut []T) remove(i int) T
```

remove takes out element i and moves later elements down. It panics if i is
out of range.

```
func [T any] (s mut []T) reserve(extra int)
```

reserve makes room for extra more elements.

```
func [T any] (s mut []T) reverse()
```

reverse reverses the list in place.

```
func [T ordered] (s mut []T) sort()
```

sort puts the list in ascending order, NaNs first as in Go. The order of
equal elements is not kept.

```
func [T any] (s mut []T) sort_by(less func(T, T) bool)
```

sort_by orders the list with less. The order of equal elements is not kept.

```
func [T __copy] (xs mut []T) split_at_mut(i int) (__Window[T, &T], __Window[T, &T])
```

split_at_mut lends xs as two windows, xs[:i] and xs[i:], that can be changed
at the same time.

```
func [T any] (s mut []T) truncate(keep int)
```

truncate drops the elements after the first keep.

## Methods on []string

```
func (s []string) join(sep string) string
```

join concatenates with sep between elements, in one allocation.

## Methods on string

```
func (s mut string) append(t string)
```

append is s += t.
