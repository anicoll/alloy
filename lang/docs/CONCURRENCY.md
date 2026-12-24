# Concurrency

## Model

- `t := go f(a)` starts a task: a stackful coroutine with its own 256 KiB stack
  (only touched pages use memory). `t.wait()` returns its result, once.
- Tasks are structured. A function that contains `go`, or a `scope { }` block,
  doesn't finish before its tasks do. There are no detached tasks and no
  WaitGroup.
- Workers (one per CPU, at least two; `ALLOY_THREADS=n` overrides) each run a
  queue of tasks and steal from each other. Scheduling is cooperative: a task
  gives up its worker when it blocks, sleeps, finishes or calls `sync.Yield()`.
- Data races are compile errors: tasks borrow under the usual rules.

## Guarantees

- **Cancellation** is cooperative. A `?` that leaves a function cancels its
  scopes, then waits for them. In a cancelled scope, a channel operation or
  sleep that would block returns early (`send` drops the value, `recv` gives
  `None`), and `cancelled()` is true. An operation that can complete at once
  still does. `wait`, scope exit, `Mutex`, `RWMutex` and file I/O are not
  interrupted.
- **Deadlock**: if every task is blocked and no timer is pending, the program
  panics with `all tasks are asleep - deadlock!`.
- **Stack overflow** in a task, a generator or `main` panics with
  `stack overflow` (exit 2), whatever the frame size.
- **Timers and blocking I/O**: a monitor thread adds a spare worker when a timer
  is late because every worker is computing, or when runtime I/O (read, open,
  directory listing, write) blocks while other work waits. Such a timer is
  at most about 10 ms late; blocked I/O hands over within about 20 ms.
- A result nobody waits for is dropped on a task's stack, so `drop` methods may
  block.
- Stacks left idle by a burst have their memory released after 200-400 ms.

## Library

| | |
|---|---|
| `parallel(items, f)` | `f` on every item over all CPUs, results in order |
| `parallel_mut(items, f)` | `f` may change its item: `func(x) { x.N++ }` |
| `a, b := xs.split_at_mut(i)`, `for w := range xs.chunks_mut(n)` | windows that tasks can change at the same time: `go f(w)` |
| `sync.TryParallel(items, f)` | `f` returns `Result`; one task per item; the first `Err` cancels the rest and is returned |
| `time.After(d)` | a `chan time.Time` that yields once; one allocation, no task |
| `time.WithTimeout(d, f)` | `Result` of `f`; on timeout cancels `f`, **waits for it**, returns `Err` |
| `sync.NewSemaphore(n)` | `With(f) bool`, `Acquire() bool`, `Release()`; false means cancelled, no permit |
| `sync.NewRWMutex(v)` | `Read(func(v T))`, `Write(func(v mut T))`; served in arrival order |
| `gen(body)` | a generator, below |

A channel has no automatic close. Close it after a scope that holds the senders:

```go
func producers(ch chan int, n int) {
	scope {
		for i := 0; i < n; i++ {
			go produce(ch, i)
		}
	}
	close(ch)
}
```

Sender handles that close on the last drop were considered and left out: the
count can reach zero between two spawns and close the channel early.

## Generators

A coroutine with its own stack, resumed by whoever asks for the next value. The
scheduler is not involved.

```go
func count() Gen[int] {
	return gen(own func(yield func(own int) bool) {
		for i := 0; yield(i); i++ {
		}
	})
}

for v := range count() {
	if v == 3 {
		break
	}
}
```

- `yield` returns false when the generator is dropped part way; the body must
  then return, which drops its locals. Yielding again panics.
- The body runs as part of the consumer's task: it may block, and the consumer's
  cancellation reaches it.
- `yield` while a task scope is open inside the body panics.
- Each live generator holds a 256 KiB stack mapping from the first `next` to
  the end.

## Replaying a schedule

`ALLOY_SCHED_SEED=n` runs all tasks on one thread and picks the next one at
random from the seed, also switching at random at spawns, waits, channel and
lock operations. The same seed gives the same schedule. Timers use a virtual
clock: they fire when nothing else can run (and now and then otherwise), so
`time.Since` doesn't see the sleep. Limits: `Atomic` operations are not switch
points, a loop that makes no runtime call never switches, and a blocking read
that needs another task to run hangs.

## Costs

x86-64, 4 CPUs shared with other load, `-O3`, medians of 5 runs. Go 1.27 running
the same shape of program.

| operation | Alloy | Go |
|---|---|---|
| spawn one task and wait | 109 ns | 540 ns |
| channel send+receive, unbuffered | 77 ns | 207 ns |
| channel send+receive, buffered (128) | 23 ns | 51 ns |
| mutex, 8 tasks contending, per lock | 236 ns | 111 ns |
| `parallel` over 8 trivial items | 1.7 µs | 1.8 µs |

The Go spawn figure includes the channel its result comes back on.

## Limits

- A heavily contended `Mutex` is about twice as slow as Go's.
- No preemption: a task that computes without blocking keeps its worker.
  Other queued tasks wait, except those woken by a late timer.
- A blocking `extern` C call is not noticed by the monitor: other workers take
  over its queue, but with `ALLOY_THREADS=1` nothing does unless a timer is due.
- The floating-point control state (rounding mode) is not saved across a task
  switch. Only C code could change it.
- Task switching is tested on x86-64 only. The aarch64 code has not been built
  or run.
