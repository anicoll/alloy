---
title: "Package testing"
description: "Package testing is what \"alloyc test\" runs. A test is a function"
---

# Package testing

Package testing is what "alloyc test" runs. A test is a function
func TestX(t mut testing.T) in a file whose name ends in _test.alloy.

Error and Errorf record a failure and go on. Fatal and Fatalf record it and
end that test at once: each test runs in a process of its own, and deferred
calls are not run.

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

T is the state of one running test.

```
func (t mut T) Error(msg string)
```

Error prints msg and marks the test as failed; the test goes on.

Uses: stdio

```
func (t mut T) Errorf(format string, args ...any)
```

Errorf is Error of the formatted text.

```
func (t mut T) Fail()
```

Fail marks the test as failed; the test goes on.

```
func (t mut T) FailNow()
```

FailNow ends the test at once as failed.

Uses: process

```
func (t T) Failed() bool
```

Failed reports whether the test has failed.

```
func (t mut T) Fatal(msg string)
```

Fatal prints msg and ends the test at once as failed.

Uses: stdio, process

```
func (t mut T) Fatalf(format string, args ...any)
```

Fatalf is Fatal of the formatted text.

```
func (t mut T) Log(msg string)
```

Log prints msg.

Uses: stdio

```
func (t mut T) Logf(format string, args ...any)
```

Logf is Log of the formatted text.
