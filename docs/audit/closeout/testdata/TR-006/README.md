# TR-006: a cgo package reports TRANSFORMED but the overlay is not applied (UNRESOLVED, P2)

`cgo/` is a package with `import "C"` and a loop that makes no cgo call (the audit's fixture is now declined because the loop calls `C.twice`: `retained_across_unproven_call`). `control_no_cgo/` is the same program without cgo. The buffer is a stack allocation, so reuse is observable as one extra malloc (this is also RT-003). Observed at 1f7260d:

    H=docs/audit/testdata/_storage-transform-runtime-harness.sh
    $H docs/audit/closeout/testdata/TR-006/cgo
      TRANSFORMED main.go:18:14 in f (buf)   rewritten: "294000 4 mallocs: 0"   (identical to original: the rewrite did not take effect)
    $H docs/audit/closeout/testdata/TR-006/control_no_cgo
      TRANSFORMED main.go:14:14 in f (buf)   rewritten: "294000 2 mallocs: 1"   (original: 0; the rewrite took effect)

The overlay for the cgo package replaces a go-build cache path (`.../<hash>-d`), not a source file, which the compiler ignores. Invariant: TRANSFORMED means the rewrite is in the built program. No unsafety, a false report.

Status after the closeout fix: CONTAINED (`cgo_package_overlay_unsupported`). Regression: `TestCgoPackageDeclines` (internal/reuse; skipped without cgo or a C compiler).
