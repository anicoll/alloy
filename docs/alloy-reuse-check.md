# alloy reuse-check: memory used after it was given back (#193)

`alloy reuse-check` looks for memory that is still in use after it went back to
a `sync.Pool`, or after its buffer was truncated and filled again. It reads the
source and changes nothing. It needs no profile.

```sh
go run ./cmd/alloy reuse-check ./...
go run ./cmd/alloy reuse-check -format=json -dir=/path/to/module ./...
```

An empty list of findings does not show that a program is correct. Read
[What it does not see](#what-it-does-not-see) first.

## Findings

| Code | Meaning |
|---|---|
| `use_after_put` | Memory is read, written or passed on after `Put`. |
| `returned_after_put` | A result points into memory that is already back in the pool. |
| `double_put` | One value goes back twice, so two later `Get` calls can return the same memory. |
| `escaped_before_put` | A global, a field, a map, a channel or a goroutine still holds the memory at `Put`. |
| `stale_reuse` | A slice of the earlier contents is used after `buf = buf[:0]` and new writes. |

Each finding has a `path`: where the memory comes from, where it goes back and
where it is used, in the order in which that happens. It also has a `fix`.

Each finding has a `confidence`:

- `definite`: on every path to the misuse the memory was given back first, and
  the value can be nothing else.
- `possible`: one of the two does not hold, or the tool cannot tell. Every
  `stale_reuse` is possible, because the tool does not compare lengths: code that
  filters a slice in place reads ahead of what it writes and is correct.

Possible findings are hidden unless you pass `-possible`, because most of them
are false (see [Measured rates](#measured-rates)). The report always gives their
number.

## Result and exit code

| `result` | Meaning | Exit code |
|---|---|---|
| `findings` | At least one finding is definite. | 1 |
| `possible_findings_only` | No finding is definite. `possible_findings` has the number. | 0 |
| `no_findings_with_gaps` | Nothing was found, but some code was not followed. | 0 |
| `no_findings` | Nothing was found and nothing was left out that the tool knows of. | 0 |

The exit code is 2 if the check could not run.

The report also lists what the tool did not follow:

- `gaps`: calls that got pooled memory and whose code is not known, such as
  interface methods, function values and functions that call themselves. A `Put`
  of a part of a value, or of something that the function reaches through a slice
  or a map, or through more than four pointers, is listed here too.
- `unfollowed`: functions that are too large to check.
- `assumed`: functions that were taken to keep none of their arguments, because
  their documentation says so. `(io.Writer).Write` is one.

## Measured rates

The check ran on 20 open-source modules that use `sync.Pool`. Ten were used
while the tool was written. The other ten were held out, and ran for the first
time when the tool was thought to be ready.

**False reports.** Every finding was classified by hand from the source, before
the last corrections:

| Modules | Findings | Real | Harmless | False |
|---|---|---|---|---|
| Used for tuning (10) | 23 | 1 | 0 | 22 |
| Held out (10) | 37 | 1 | 5 | 31 |
| Total | 60 | 2 | 5 | 53 |

"Harmless" means that the report is true but cannot do damage in the program as
it is. So 88% of the findings were false, and 97% did not matter. This is why
possible findings are hidden by default.

Two of the 60 were definite. Both were in held-out modules and both were false.
Their causes were corrected. The held-out set can therefore no longer serve as an
independent test, and the rate of false definite findings on new code is not
known.

Both real ones were possible findings. A default run does not show them.

With the final version, the 20 modules have 58 findings: 21 in the first group
and 37 in the second. All are possible and none is definite. These were not
classified again.

**Planted faults.** In copies of the modules, each `sync.Pool` `Put` was doubled
in one run, and each deferred `Put` was moved to the front in another:

| Planted fault | Places | Found | Of these, definite |
|---|---|---|---|
| `Put` twice | 210 | 188 (90%) | 160 (76%) |
| `Put` before the last use | 61 | 56 (92%) | 37 (61%) |

18 of the 22 missed double `Put`s are in one module that uses its pools through
an interface.

A planted fault is simpler than most real ones, so expect less on real code.

`internal/reusecheck/testdata/cases` has 23 faulty programs, each with a correct
twin. All 23 faults are found, 13 of them as definite, and the 23 twins have no
finding. A default run therefore shows 13.

## What it does not see

- **Interface methods and function values.** What an unknown call does with the
  memory is a gap, except for the functions listed under `assumed`. A pool that
  is used through an interface is not seen at all.
- **Other pools.** Only `sync.Pool` counts, and functions that wrap it. A free
  list made from a channel or a slice does not.
- **Pointer fields.** After `Put(x)`, buffers held by `x` count as given back.
  Other values that `x` points to do not, and neither does a slice that a caller
  owns and `x` only refers to.
- **Elements.** All elements of a slice or map are one object, and so are the
  fields of a struct that is copied or returned as a whole. What is found for
  one of them is always possible. A loop that puts back each element of a
  slice or a map gives a false `double_put`.
- **The same value from two calls.** If the code of a call is not known, or it
  returns an element, two calls can return the same value. They count as two
  values, and a `Put` of the result is a gap.
- **Errors.** An `error` that holds pooled memory is not followed.
- **`defer` in a loop over a function.** In `for x := range f`, with `f` a function,
  a deferred `Put` in the body is ignored.
- **Panics.** The way through `recover` is not checked.
- **Goroutines.** Memory that a goroutine still uses at `Put` is found. The order
  of events between goroutines is not, except for a call to a `Wait` method. A
  function that starts a goroutine with a `Put` in it has a gap.
- **Large functions.** They are listed under `unfollowed`.
- **Files left out by build tags.** Use `-tags`.
- **Test files.**

A suspected bug in someone else's project needs a check by hand, and a program
that shows the fault, before anyone reports it.
