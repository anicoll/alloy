# Workload set v2 (issue #20 §4)

Frozen before any tuning, transformation work or measurement on these
workloads. Changing a workload after measurement requires a new version of
this file, not an edit.

| Workload | Class | Pattern in the source | Public code |
|---|---|---|---|
| `bench/reusebuf` | byte pipeline (development) | per-message `make` + `copy` + consume | no |
| `bench/httpreq` | HTTP request processing | `http.ReadRequest`, per-request body buffer, `io.ReadFull` | `net/http` |
| `bench/compress` | compression | per-block defensive copy then `flate.Writer.Write` | `compress/flate` |
| `bench/pprofparse` | **pinned public workload** | allocations all inside `github.com/google/pprof/profile` (version pinned by `go.mod`/`go.sum`) parsing a deterministic profile | yes |
| `bench/jsonparse`, `bench/mutablecache` | frozen holdout (v1, `HOLDOUT.md`) | nested returned structures; long-lived slots | no |

An operation is one batch (`reusebuf` 64 messages, `httpreq` 16 requests,
`compress` 4 blocks of 8–32 KiB, `pprofparse` one parse of a 1 500-sample
profile). Inputs are produced by `bench/internal/measure.Rand` from `-seed`.

`pprofparse` cannot be hand-optimised or transformed at the application level:
the allocations belong to a dependency, so it supplies baselines A, B and D
only. That is a finding about the approach, not an omission.

Not built: worker pool, graph builder and logging workloads from the issue's
list; the set above covers byte pipeline, JSON parser, mutable cache, HTTP,
compression and one public workload.
