# #117 Gate 3 — coverage report and B1 decision

Baseline `4588d0f` (pre-#117); after = `fc59d32` (Gates 1–2 merged).
`golife analyse -format json` over `cmd/demo` and every `bench/*/`
package with a `main.go` (18 workloads, 311 sites total), plus the
99-fixture `testdata` corpus from Gate 1.

## Model coverage: `model_checked` / total

| Target | Before | After |
|---|---:|---:|
| `cmd/demo` | 0 / 21 | 0 / 21 |
| bench workloads (18) | 0 / 290 | 0 / 290 |
| `testdata` corpus (99 fixtures) | 5 / 517 | 10 / 517 |
| All measured | 5 / 828 | 10 / 828 |

Detail (demo + bench): before, all 311 sites were
`model_unsupported`; after, 297 `model_unsupported` and 14
`model_violation` — localised violations that were previously
discarded whenever any construct was unsupported (CC-011). No
`model_checked` on realistic workloads in either measurement: the
blocker there is model *translation* completeness (loops,
unmodelled callees, non-straight-line control flow), not plan
consumption. Gate 1's fixture-corpus gain (5→10, `model_scope_end_only`
4→0) is where plan consumption shows up. B5 is therefore reported,
not resolved: the model still adds no `model_checked` verdicts on
realistic programs.

## Native coverage (`run -shadow native`, `cmd/demo`)

| Metric | Before | After |
|---|---:|---:|
| `plan_validated` | 0 | 2 |
| `plan_ambiguous` | 10 | 8 |
| `violations` | 11 | 10 |

`testdata/target_transfer`: `plan_validated 1, plan_ambiguous 0,
violations 0` (Gate 2).

## B1 decision

Drop the runtime channel wrapper; retain conservative rejection
(see `LIMITATIONS.md` §8). One distinct opaque-boundary site on
`cmd/demo` (two gap lines for one call), contained by declining;
a wrapper would need runtime interposition on channel operations,
risking synchronization semantics and new observer effects.
