---
title: "Package sync"
description: "Package sync. Mutex, Atomic, channels and tasks are built in."
---

# Package sync

Package sync. Mutex, Atomic, channels and tasks are built in.

## Functions

```
func NewRWMutex[T any](v own T) RWMutex[T]
```

NewRWMutex puts v behind a readers-writer lock.

```
func NewSemaphore(n int) Semaphore
```

NewSemaphore returns a semaphore with n permits.

```
func NumCPU() int
```

NumCPU is the number of CPUs the program can use.

```
func TryParallel[T any, U any](items []T, f func(T) Result[U]) Result[[]U]
```

TryParallel runs f on every item, each in its own task, and returns the
results in order. The first Err cancels the other tasks and is the result,
once they have all returned.

```
func Yield()
```

Yield lets other tasks run.

## Types

### RWMutex

```
type RWMutex[T any] struct { /* unexported fields */ }
```

RWMutex guards a value that many may read at once or one may write. Like
Mutex, don't lock it again from inside Read or Write.

```
func [T any, U __owned] (m RWMutex[T]) Read(f func(T) U) U
```

Read runs f while holding the lock for reading and returns what f does, if
anything; other readers may run too.

```
func [T any, U __owned] (m RWMutex[T]) Write(f func(mut T) U) U
```

Write runs f, which may change the value, while holding the lock alone, and
returns what f does, if anything.

### Semaphore

```
type Semaphore struct { /* unexported fields */ }
```

Semaphore bounds how many tasks are inside With or between Acquire and
Release.

```
func (s Semaphore) Acquire() bool
```

Acquire waits for a permit. False means the task was cancelled while waiting
and holds none.

```
func (s Semaphore) Release()
```

Release gives back a permit taken with Acquire.

```
func (s Semaphore) With(f func()) bool
```

With runs f holding a permit. False means f did not run: see Acquire.
