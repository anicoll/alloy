# Closeout fixtures (#92)

Used by `cmd/golife/reuse_closeout_test.go`, together with the audit reproducers in
`docs/audit/closeout/testdata/`.

- `rt003_growth/`: RT-003, growth form. Stock Go allocates the append loop; the growth rewrite
  must not allocate more (`TestGrowthDoesNotAddHeapAllocationRT003`). Status: no defect, regression.
- RT-003 `docs/audit/closeout/testdata/RT-003`: contained, `TestReuseDoesNotAddHeapAllocationRT003`.
- RT-001 `docs/audit/closeout/testdata/RT-001/typed_slice_min`: fixed in #121, `TestTypedSliceRetentionRT001`.
- RT-001 `rt001_retention`: the other ways out of an iteration,
  `TestTypedRetentionExitsRT001`.
- CF-004 `docs/audit/closeout/testdata/CF-004/*`: refuted, safe behaviour pinned by `TestGoexitDeferredReadersSafeCF004`.
- CC-011: no fixture. The model's discarded violation has no fixture where it changes a decision (the one
  reproducer, `REPRO-CC-003/sync_callee`, is a model-scope artefact; the analyser's release is correct), so no
  known-defect test is added. Deferred to B3 (the model must evaluate `SiteReport.Releases`).
