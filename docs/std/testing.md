---
title: "Package testing"
description: "Package testing is what \"alloyc test\" runs. A test is a function"
---

# Package testing

Package testing is what "alloyc test" runs. A test is a function
func TestX(t testing.T) in a file whose name ends in _test.alloy.


```go
func TestSum(t testing.T) {
	if got := sum([]int{1, 2}); got != 3 {
		t.Errorf("got %d, want 3", got)
	}
}
```

Error and Errorf record a failure and go on. Fatal and Fatalf record it and
end that test at once: it has the process to itself, and deferred calls are
not run.

Many tests run at the same time. Memory is no concern, but files, ports and
other programs are shared: use TempDir for files, port 0 for a free port, and
Lock where there is only one of something.

A benchmark is a function func BenchX(b mut testing.B) that does the thing
being timed b.N times; "alloyc test -bench ." finds b.N and prints the time of
one round. Give results to testing.Keep, or the optimiser may drop the work,
and take constant sizes through testing.Opaque, or it may do the work while
compiling.


```go
func BenchSum(b mut testing.B) {
	for i := 0; i < b.N; i++ {
		testing.Keep(sum(testing.Opaque(1000)))
	}
}
```

## Functions

```
func Keep[T any](v T)
```

Keep makes the optimiser treat v as used, at no other cost.

```
func Opaque(v int) int
```

Opaque returns v in a way the optimiser can't see through, so that work on
it is not done at compile time.

```
func RunBegin() T
```

RunBegin is what "alloyc test" calls before a test.

```
func RunBenchmark(name string, nanos string, f func(mut B))
```

RunBenchmark is what "alloyc test" calls: it runs f with a growing N until a
run takes nanos nanoseconds, then prints the time of one round.

Uses: stdio, process

```
func RunEnd(t T)
```

RunEnd is what "alloyc test" calls after a test, which can only pass by
getting here.

Uses: process

```
func RunNext() int
```

RunNext is what "alloyc test" calls to get the number of the next test, or -1.

Uses: process

## Types

### B

```
type B struct {
	N int
	// unexported fields
}
```

B is the state of one running benchmark.

```
func (b mut B) Error(msg string)
```

Error prints msg and marks the benchmark as failed; it goes on.

Uses: stdio

```
func (t mut B) Errorf(format string, args ...any)
```

Errorf is Error of the formatted text.

```
func (b mut B) Fatal(msg string)
```

Fatal prints msg and ends the benchmark at once as failed.

Uses: stdio, process

```
func (t mut B) Fatalf(format string, args ...any)
```

Fatalf is Fatal of the formatted text.

```
func (b mut B) Log(msg string)
```

Log prints msg.

Uses: stdio

```
func (t mut B) Logf(format string, args ...any)
```

Logf is Log of the formatted text.

```
func (b mut B) ResetTimer()
```

ResetTimer forgets the time counted so far.

Uses: clock

```
func (b mut B) SetBytes(n int)
```

SetBytes says how many bytes one round handles, to have MB/s printed too.

```
func (b mut B) StartTimer()
```

StartTimer counts the time from here. The timer runs when a benchmark starts.

Uses: clock

```
func (b mut B) StopTimer()
```

StopTimer leaves what follows out of the time, such as making test data.

Uses: clock

### T

```
type T struct { /* unexported fields */ }
```

T is the state of one running test. Tasks can share it.

```
func (t T) Alone()
```

Alone waits until no other test runs, and lets none run until this one has
ended. It is for tests that measure time. The others go first, so that they
needn't wait.

Uses: process

```
func (t T) Error(msg string)
```

Error prints msg and marks the test as failed; the test goes on.

Uses: stdio

```
func (t T) Errorf(format string, args ...any)
```

Errorf is Error of the formatted text.

```
func (t T) Fail()
```

Fail marks the test as failed; the test goes on.

```
func (t T) FailNow()
```

FailNow ends the whole test at once as failed.

Uses: process

```
func (t T) Failed() bool
```

Failed reports whether the test has failed, or in a part of it, the part.

```
func (t T) Fatal(msg string)
```

Fatal prints msg and ends the whole test at once as failed.

Uses: stdio, process

```
func (t T) Fatalf(format string, args ...any)
```

Fatalf is Fatal of the formatted text.

```
func (t T) Lock(names ...string)
```

Lock waits until no other test holds any of names, and holds them until the
test ends. Tests that use the same port, database or file take the same name.
The time limit doesn't count while a test waits. A test names everything in one
call, so that no two tests wait for each other.

Uses: process

```
func (t T) Log(msg string)
```

Log prints msg.

Uses: stdio

```
func (t T) Logf(format string, args ...any)
```

Logf is Log of the formatted text.

```
func (t T) Run(name string, f func(T)) bool
```

Run runs a part of the test, f, and reports whether it passed. What the part
prints with its own t starts with its name. Run is an ordinary call, so parts
run one after another, or at the same time if tasks call it:


```go
parallel(cases, func(c) {
	t.Run(c.name, func(t) { check(t, c) })
})
```

Fatal and Skip end the whole test, not only the part.

```
func (t T) Skip(why string)
```

Skip prints why the test can't be run here and ends all of it at once. It has
neither passed nor failed, unless Error or Fail was called before in any part.

Uses: stdio, process

```
func (t T) Skipf(format string, args ...any)
```

Skipf is Skip of the formatted text.

```
func (t T) TempDir() string
```

TempDir makes a new directory and returns its path. It is removed when the test
has ended, however it ends, and so is all else in os.TempDir().

Uses: files, env
