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

t.MaxAllocs(limit, f) runs f twice (once uncounted) and fails the test if
the counted run allocates more than limit times; benchmarks print
allocs/op and B/op. Only allocations Alloy code makes count.

A property test calls t.Check once with a function that draws its inputs
from a testing.Tape, and calls g.Fail(msg) when a rule breaks. "alloyc
test" runs the check on many tapes, shrinks a failure to a small one and
prints a replay token holding the tape and the scheduler seed:


```go
func TestNoRepeat(t mut testing.T) {
	t.Check(func(g mut testing.Tape) {
		xs := g.List(12, func(g mut testing.Tape) int { return g.Int(0, 9) })
		for i := 0; i < len(xs); i++ {
			for j := i + 1; j < len(xs); j++ {
				if xs[i] == xs[j] {
					g.Fail("repeated element")
				}
			}
		}
	})
}
```


```go
alloyc test -run TestNoRepeat -replay at1_...
```

The token is one argument: prefix at1_, then the version, the seed and
the draws. A token from another version is refused by name. In a check
the process ends as soon as the check ends, so code after Check does not
run in a search attempt or a replay.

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
func (t mut T) Check(f func(mut Tape))
```

Check runs f once on a tape of drawn inputs and reports the draws it
used and whether f called g.Fail. "alloyc test" owns the verdict: it
searches and shrinks from here and replays a failure from one token.

A test makes at most one Check call; a second panics. In an attempt (a
search or replay run) the process ends when the check ends, so code
after Check does not run there. A panic inside f propagates.

Uses: stdio, process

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

```
func (t mut T) MaxAllocs(limit int, f func())
```

MaxAllocs runs f twice, once uncounted as a warm-up, and fails the test
when the counted run allocates more than limit times. Allocations by
tasks f spawns count too (they run in this process); runtime-internal
ones (task records, channel buffers, stacks) do not. Nesting MaxAllocs
is not supported.

Uses: stdio

### Tape

```
type Tape struct { /* unexported fields */ }
```

Tape is the input source of one check run: a list of draws handed out in
order. A draw past the end of the tape reads as 0, so removing draws from
a tape is always a valid smaller check, and draw 0 gives the simplest
value of every mapping below.

```
func (g mut Tape) Bool() bool
```

Bool draws true or false, true when the draw is odd.

```
func (g mut Tape) Bytes(max int) []byte
```

Bytes draws a slice of at most max bytes.

```
func (g mut Tape) Fail(msg string)
```

Fail records msg as the reason this run failed. Only the first counts.

```
func (g mut Tape) Int(lo int, hi int) int
```

Int draws a whole number from lo to hi, both ends included. It panics
when hi < lo.

```
func [T any] (g mut Tape) List(max int, f func(mut Tape) T) []T
```

List draws a slice of at most max elements, each drawn by f.

```
func [T any] (g mut Tape) Pick(xs []T) T
```

Pick draws one element of xs. It panics on an empty list.

```
func (g mut Tape) Text(max int) string
```

Text draws a string of at most max bytes, any byte values included.
