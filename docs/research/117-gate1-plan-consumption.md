# #117 Gate 1 — model consumes `SiteReport.Releases`

Baseline `4588d0f` (main after #142). Measurements use
`golife analyse -format json` over every `testdata/*/main.go` fixture
(same harness before and after).

## Change

- `internal/model/frontend.TranslateWithPlans` inserts the analyser's
  release points as `OpRelease{Plan:true}` at SSA anchors in the named
  function (callee included) and removes the model's own scope-end
  release for applied plans. Plans that do not map onto exactly one
  modelled allocation and unique anchors are reported unapplied and
  the scope-end proposal remains.
- Plan releases are checked temporally (use-after-free, double
  release); alias/borrow exclusivity stays with scope-end releases,
  whose exclusivity is the transfer proof's obligation.
- `UnsupportedByFunc` attributes unsupported shapes per function.
  `applyModelCheck` localises: a violation localised to a site
  downgrades it even when unrelated constructs are unsupported
  (CC-011), and unsupported shapes only block a successful conclusion
  for sites whose allocating or release functions are affected.
- `TestClosureSpawnCandidate` now asserts the analyser's release in
  `launch$1` (the spawned closure), not the model's scope-end release.

## Corpus measurement (517 sites, 99 fixtures)

| Metric | Before (main) | After Gate 1 |
|---|---:|---:|
| model_checked | 5 | 10 |
| model_scope_end_only | 4 | 0 |
| model_unsupported | 504 | 389 |
| model_violation | 3 | 117 |
| not_modelled | 1 | 1 |

The violation increase is the CC-011 fix surfacing localised shadow
violations that were previously discarded whenever any construct was
unsupported. `model_checked_join` and `ver001_scope_end` move from
`model_scope_end_only` to `model_checked` (the analyser's plan is now
evaluated); `model_violation_local_spawn`'s analyser plan (release in
`consume`) is sound and the site is `model_checked`. `cmd/demo`: 0/21
`model_checked` before and after (11 `model_violation`, 10
`model_unsupported` after) — demo's model remains unsound for unrelated
reasons (unmodelled `fmt.Println`, channel allocs); plan consumption
alone does not fix those. The issue's 8/1041 baseline was measured on a
different (audit) corpus; this harness is the reproducible before/after
for this gate.

## Tests

- `internal/model/frontend/plan_test.go`: plan replaces scope-end
  release; seeded early release detected as `use_after_free`;
  unmappable plan not applied.
- `testdata/model_violation_unrelated_unsupported` + regression test:
  localised violation survives unrelated `fmt.Println` unsupported.
- Full `go test ./internal/model/... ./internal/lifetime/` green.
