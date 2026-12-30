# Concurrency

## Model

- `t := go f(a)` starts a task: a stackful coroutine with its own 256 KiB stack
  (only touched pages use memory). `t.wait()` returns its result, once.
  A blocked task uses only about 200 bytes of stack, but holds one 4 KiB page
  for it (plus about 0.63 KiB of page tables per stack on x86-64), so about
  4.85 KiB in all on Linux. The runtime asks for small pages
  (`MADV_NOHUGEPAGE`), so multi-size THP does not back that page with a 16 KiB
  block; on hardware with larger pages (16 KiB on macOS on Apple silicon,
  64 KiB on some arm64 Linux) one page is the least a blocked task can hold.
  Generators use the same stacks and cost the same while suspended.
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
  still does. Socket operations and reads of pipes and terminals are
  interrupted too and return an error. `wait`, scope exit, `Mutex`, `RWMutex`,
  file I/O and writes to standard output are not.
- **Deadlock**: if every task is blocked, no timer is pending and none waits
  for a descriptor, the program panics with
  `all tasks are asleep - deadlock!`.
- **A panic** in any task ends the program. An `http.Server` can limit it to a
  request: see [Panics in handlers](#panics-in-handlers).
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

## Networking

Sockets are non-blocking. An operation that would block parks its task in an
epoll poller that the scheduler's idle workers sleep in; busy workers look at it
when their queue runs out, and the monitor thread does when all of them compute.
A program that starts no task waits in `poll` instead and pays nothing for the
scheduler. A regular file never parks; a slow disk is handled by the monitor as
before. Name lookups run `getaddrinfo` on a helper thread.

- **Deadlines** are per connection: `SetTimeout(d)` gives reads and writes `d`
  from now. An expired one gives an error for which `net.IsTimeout` is true.
- **Cancellation** ends a blocked accept, connect, read, write or lookup with an
  error for which `net.IsCancelled` is true.
- **Sharing**: `net.Conn` methods only borrow the connection, so one task may
  read while another writes. Closing needs it exclusively, so no task can be
  inside a call on a closed socket.
- **Shutdown**: `Listener.Shutdown` ends an `Accept` in another task,
  `Conn.CloseRead` a read. `Server.ServeUntil` stops accepting on the signal,
  closes idle connections, gives requests in progress `ShutdownTimeout` and then
  cancels them.
- Standard output is flushed before a task waits on a socket, so what a server
  printed is seen.

`http.Server` answers one request at a time on each connection, with keep-alive
and chunked bodies; for HTTP/2 see below. It refuses with 400 a request that has both
`Content-Length` and `Transfer-Encoding`, unequal lengths, a space before a
header's colon, folded lines or bare line feeds, a malformed `Host` or malformed
trailers. If the target is a whole URL, its host is what `Request.Header("Host")`
gives. Limits and their defaults:
header 64 KiB and 10 s, body 10 MiB and 30 s, write 30 s, idle 60 s. The sizes and
extensions of a chunked body's chunks may take 16 KiB more than 16 bytes for each
chunk and twice its data.

`MaxConns` and `MaxConnsPerIP` are off. With `MaxConns`, a client that finds all
places taken gets that of the connection that has been idle longest; those with a
request in progress and HTTP/2 connections keep theirs. Without `MaxConnsPerIP`
one address can still take every place by starting requests and not finishing
them. There is no way for a handler to take over the connection.
An idle connection costs about 10 KiB of memory
(about 9.6 KiB marginal, RSS plus page tables, on x86-64 Linux); 10,000 of
them are in the tests. With `Server.Compress`, one that has had a compressed
response keeps more: 14 to 85 KiB were measured, the most after a large one.

### HTTP/2

`ServeTLS` offers HTTP/2 (RFC 9113) in the handshake, and HTTP/1.1 to clients
that don't know it. `srv.HTTP2 = false` leaves only HTTP/1.1. An HTTP/2
connection has a task that reads frames, a task that writes them, and two
for each request: the handler's is in a scope of its own, so that a reset of
the stream cancels it alone. All end when the connection does. `ContainPanics`
ends only the stream, and a shutdown sends GOAWAY, finishes the streams that
are open and cancels them after `ShutdownTimeout`.

Flow control works per stream and per connection. A handler that doesn't read
its body, or a client that doesn't read a response, holds up that stream only:
the server buffers 64 KiB each way and the handler's next `Read` or `Write`
waits. The limits against hostile clients are in the comment of
`Server.HTTP2`. An idle HTTP/2 connection took about 50 KiB of memory, where
an idle https one with HTTP/1.1 takes about 40 KiB. There is no server push,
priorities are ignored, and there is no HTTP/2 without TLS. A program that
serves https carries the code whether it sets the field or not, about 130 KiB
of it; one that serves only plain HTTP, or is a client, doesn't.

On loopback, with Go's client as the load, a 13-byte response took 13 to 23 us
of server CPU against 30 to 34 us for Go's server, and 1 MB downloads ran at
1.2 to 1.5 GB/s on both, where the load generator was the limit.

With `Client.HTTP2`, requests to one https host share a connection. It has no
task of its own: tasks are structured, and a `Client` has no scope that could
hold one. The requests that wait on the connection do its work. One at a time
reads, for all, until what it waits for has come, then another takes over, and
whoever has something to send writes what all have queued. So nothing runs
while no request does: nothing keeps the program alive or can deadlock, and
what the server sent meanwhile (a PING, a GOAWAY, its close) is found when the
next request starts, before it is sent. A connection is closed when the last
handle goes, the pool's (`CloseIdle`, or the `Client` itself) or a request's.

A request's time limit, its cancellation and the drop of a `StreamResponse`
reset its stream only. A response that nobody reads holds up its own stream,
with up to 256 KB buffered. A connection carries as many requests as the server
allows, at most 100; more make another connection, so none waits for a stream
that its own task would have to free. A connection that said nothing while a
request on it timed out takes no new ones until it is heard from, and is closed
once its requests are gone. A program that uses `http.Client` carries the code,
about 110 KB of it, whether it sets the field or not.

On loopback, against Go's server and then Alloy's, 64 tasks with a 13-byte
response made about 30 k and 75 k requests a second over one HTTP/2
connection, against 75 k and 110 k over 64 HTTP/1.1 ones; Go's HTTP/2 client
made 25 k and 45 k. 1 MB downloads are slower than over HTTP/1.1: about 450
and 500 a second against 1000 and 2500, and 500 for Go's client.

### Panics in handlers

A panic in an `http.Server` handler ends the program, like any other. A server
that would rather lose one request than all of them can ask for it:

```go
srv := http.NewServer()
srv.ContainPanics = true
```

Then a panic in a handler, or in a task or generator it started, ends only that
request. The panic and its stack trace go to stderr as always. The client gets
`500 Internal Server Error` and the connection is closed; if part of the
response had been sent, the connection is broken off so that the client can tell
(an HTTP/1.0 client gets a reset, which may cost it data it hadn't read). Tasks
of the request are cancelled and waited for, as when an error leaves their
scope.

It is off by default because nothing is unwound, so it is no substitute for
returning `Err`:

- `defer` and `drop` don't run. Memory, files and sockets that the request owned
  are leaked, and so is the stack of a generator that was not at its end, so a
  server that panics often grows. A permit taken with
  `Semaphore.Acquire` is not given back; one taken by `With` is.
- A `Mutex` or `RWMutex` that was locked for changing at that moment stays
  unusable, because its value may be half changed. Every later use panics with
  `lock of a mutex that a panic left locked`, which in a handler is again a 500.
  An `RWMutex` that was only being read is released.
- A handler that changes what it captured can't be called again after a panic in
  it: each call panics as if it were still running. Keep such state in a `Mutex`
  or `Atomic`.
- A generator that has yielded inside `Mutex.with` when the request ends leaves
  the lock held.
- A `Task` handle that the handler gave away, through a channel say, has no result
  to give if that task panics. Whoever waits for it panics too, which outside such a
  handler ends the program.
- The request ends only once its tasks do. One that never blocks or checks
  `cancelled()` holds it up.

Running out of memory, a stack overflow and a deadlock still end the program.

### TLS

`crypto/tls` drives the system's OpenSSL 3 through memory buffers; OpenSSL never
touches the socket. The rules above hold for `tls.Conn` too:

- One task may read while another writes. A lock per connection covers each call
  into OpenSSL, and no task parks while holding it. A reader never waits for a
  writer, so two peers that both send a lot can't block each other.
- Handshake, read and write each end at their deadline and when cancelled.
  `Accept` doesn't do the handshake: the connection's own task does.
- A failed or abandoned write leaves out the message that says the data is
  complete, so the peer sees a cut connection. Closing otherwise sends it, and
  waits up to 5 s if the socket is full.
- The work itself (about 0.3 ms for a handshake) keeps its worker.

Against Go 1.27 clients, with a P-256 certificate and X25519, on loopback and a
busy machine: a handshake with one byte each way took 0.6 to 0.8 ms of CPU time
on an Alloy server and 0.8 to 0.9 ms on a Go one; sending took 0.8 s per GB on
both. Without that choice of X25519 a Go 1.27 client prefers P-384 to it, which
OpenSSL 3.0 computes ten times slower.

### HTTP speed

`bench/http` holds a closed-loop load generator in C, `server.alloy` and the
same two handlers with Go's `net/http`. Loopback, x86-64, 4 CPUs that were busy
with other work (load average 10 or more), so throughput and latency move a lot
between runs; CPU time per request is steadier. Ranges are over five 2 s runs,
server and generator on the same CPUs, Go 1.27.

| connections | handler | Alloy req/s | Go req/s | Alloy CPU/req | Go CPU/req |
|---|---|---|---|---|---|
| 64 | hello | 140-200 k | 47-71 k | 3.4-6.6 us | 15-16 us |
| 64 | JSON, 10 items | 126-164 k | 39-78 k | 4.2-7.6 us | 17-19 us |
| 512 | hello | 114-136 k | 49-54 k | 4.5-6.3 us | 14-16 us |
| 512 | JSON, 10 items | 107-118 k | 34-61 k | 4.9-6.2 us | 18 us |

With a single connection, each request waking an idle process, the two are alike:
tens of microseconds, mostly the kernel's wake-up. Go's server does more per
request (contexts, header maps, more checks), so this compares the two as they
come, not the same work. One request is about one `recv`, one `send` and a
twentieth of an `epoll_wait`.

## Replaying a schedule

`ALLOY_SCHED_SEED=n` runs all tasks on one thread and picks the next one at
random from the seed, also switching at random at spawns, waits, channel and
lock operations. The same seed gives the same schedule. Timers use a virtual
clock: they fire when nothing else can run (and now and then if something always
can), so `time.Since` doesn't see the sleep. A run that waits for a socket or a
pipe too gives it up to 0.1 s before a timer fires, and depends on when data
arrives, so there the same seed can give another schedule. Limits: `Atomic` operations are not switch
points, a loop that makes no runtime call never switches, and a blocking read
that needs another task to run hangs.

`alloyc test -orders n` runs each test with the seeds 1 to n, and names the first
that fails. It finds what is not a data race but still depends on the order, such as
a counter that is read and written under two separate locks: that failed in 1 of 500
ordinary runs, and with 37 of 100 seeds.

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
- Linux before 6.13 has no `MADV_GUARD_INSTALL`, so each stack costs two
  mappings instead of one. The runtime then caps stacks at about 30,700 with
  the default `vm.max_map_count` (65,530), leaving room for the rest of the
  program; tasks beyond the cap wait for a stack, and if a blocked one needs
  one to run, the program panics with
  `out of memory: cannot allocate a task stack`. Raising `vm.max_map_count`
  helps.
