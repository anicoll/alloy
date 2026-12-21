# Implicit allocations in attribution (issue #147)

`internal/flow.AllocSitesIn` lists `make`, `new` and composite literal
allocations. `Graph.ImplicitSites` lists the other allocating operations,
apart from them: nothing in analysis, planning or rewriting reads it, so
none of these operations can become eligible, and allocation IDs, ordinals,
decisions and plans are unchanged.

## Coverage of implicit allocations

Inventoried: closures (including method values), interface boxing, append
growth, string concatenation, string conversion (`[]byte`, `[]rune`,
integer), map growth, goroutine wrapper closures, defer records in loops.

Excluded per operation, with the reason counted in the report:

| reason | operation |
|---|---|
| `pointer_shaped_value` | boxing a pointer, map, channel, func or single-pointer struct |
| `constant_value` | boxing a basic constant |
| `zero_size_value` | boxing a zero-size value |
| `single_byte_value` | boxing a bool, int8 or uint8 |
| `no_appended_elements` | `append(s)` or `append(s, nil...)` |
| `zero_copy_conversion` | a converted string compared or used as a map key where it is written |
| `counted_with_make_map` | inserts on the line that makes the map; the `make_map` site takes the cost |
| `no_wrapper_closure` | `go` calling a function or literal with no arguments |
| `defer_not_in_loop` | open-coded defer, outside loops and range-over-func bodies |

Not inventoried, so their cost stays unmatched or with the callee:
allocations inside callees that are out of scope, channel wait queues
(`sudog`), goroutine stacks, panics raised by the runtime, and other runtime
internals.

## Escape status and the profile join

Most interface conversions have no position in SSA, so boxing is placed at
the instruction using the value and is always `unverified`. A conversion used
on a later line is placed there, and its cost stays unmatched. Generic
functions (`F[int]` against the profile's `F[go.shape.int]`) and
range-over-func closures never join, as for analysed sites, so they show no
cost.

`heap` and `stack` come from `go build -gcflags=-m`; anything else is
`unverified` and is not counted as heap. Only closures and boxing can be
`stack`: a non-escaping append, concatenation or conversion still allocates
once it outgrows its stack buffer. The compiler reports only the packages
named on the command line, so dependency operations are `unverified`.

A sample joins by function, file and line. A line holding an analysed site
and an implicit operation is ambiguous. The argument array SSA builds for
`append(s, x)` is never allocated, so it takes no cost.

## Change on the development workloads

Allocated bytes, `golife coverage -escape=auto`, before (`d8795aa`) and
after, go1.27.5 linux/amd64. `pprofparse` uses `-scope=dependencies`. The
frozen #119 holdout corpus was not used.

| workload | | analysed sites | implicit | ambiguous | unmatched | total |
|---|---|---:|---:|---:|---:|---:|
| reusebuf | before | 5604822336 | 0 | 0 | 19552 | 5604841888 |
| reusebuf | after | 5604822336 | 0 | 0 | 19552 | 5604841888 |
| pprofparse | before | 15501248 | 0 | 256 | 16170144 | 31671648 |
| pprofparse | after | 11165936 | 4983248 | 256 | 15522208 | 31671648 |

On `pprofparse`, 4335312 bytes that had been credited to never-allocated
`append` argument arrays moved to append growth, and 647936 bytes that were
unmatched are now attributed. Implicit cost is 4815312 bytes of append growth
and 167936 of string conversion. `reusebuf` has no cost in implicit
operations.

To reproduce, per workload:

```sh
go build -o /tmp/w ./bench/$W
/tmp/w -mode=stock -ops=$OPS -memprofile=/tmp/w.prof   # reusebuf 20000, pprofparse 50
go run ./cmd/golife coverage -format=json -escape=auto $SCOPE -profile=/tmp/w.prof ./bench/$W
```
