# Workload set for the dependency evaluation (issue #45 §8)

Adds four workloads to the v2 set and freezes them before the measurements
in `RESULTS-DEPS.md`. They use the shared `bench/internal/measure` harness,
standard library only, so `go.mod` and `go.sum` (the pinned dependency
versions) are unchanged. No analysis rule was changed after seeing their
numbers.

| Workload | Research objective | Dependency pattern |
|---|---|---|
| `bench/pprofparse` (v2) | dependency-heavy allocation | `github.com/google/pprof/profile`, pinned |
| `bench/httpreq`, `bench/compress`, `bench/reusebuf` (v2) | standard library, temporary backing storage, application loop buffers | `net/http`, `compress/flate` |
| `bench/jsondecode` | nested returned structures | `encoding/json` decode into a fresh document |
| `bench/slogbench` | logging: interface boxing and formatting | `log/slog` text handler |
| `bench/tmplrender` | template rendering: reflection and temporaries | `text/template` |
| `bench/cliparse` | short-lived CLI processing | `flag`, `strings`, `regexp` |

Development vs evaluation: `reusebuf` and `pprofparse` were used while
building the attribution and classification rules (development). `httpreq`,
`compress` and the four new workloads were measured once after the rules were
merged (evaluation). Seed 1; operations per run in `bench/eval-deps.sh`.

Not built: protobuf encoding (needs a new pinned third-party module, which
would change `go.mod`; deferred, see the decision in `RESULTS-DEPS.md`). The
older `bench/jsonparse` holdout is untouched; `jsondecode` replaces it for
this issue because it runs under the profile-capable harness.
