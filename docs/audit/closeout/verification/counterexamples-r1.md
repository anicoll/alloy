Independent verification (round 1): PR #122 at 3b3a8f9, toolchain go1.27.5.

Verdicts
- RT-003: REGRESSION (the containment works on single packages, but the filter now runs by default and breaks multi-package patterns).
- TR-004: VERIFIED.
- TR-006: VERIFIED.
- RT-001 known-defect test: VERIFIED (asserts the correct behaviour).
- CF-004 pin: VERIFIED.
- TestCloseoutComposedPasses / TestCloseoutShadowedPredeclared: VERIFIED.

New defect (REGRESSION, RT-003 change)
The StackAllocated filter moved from `-typed`-only to every run (default `-typed-escape=true`). `coverage.CompilerHeapPositions` runs `go build -gcflags=-m -o <file> <patterns>`, which fails for more than one package. So `golife reuse ./...` on a module with two or more packages now exits 1 by default. Before this PR it succeeded without -typed.

Reproducer: a module with `main.go` (package main) and `cg/cg.go` (any second package), both with a `make([]byte, 100000)` loop.
- origin/main (f4162a6): `golife reuse -out o ./...` -> "2 transformed, 0 rejected".
- PR head: `golife reuse -out o ./...` -> "golife reuse: compiler escape run: exit status 1: go: cannot write multiple packages to non-directory /tmp/golife-escape-.../prog", exit 1.
- PR head with `-typed-escape=false`, or with a single package `.`, works.
The error is loud, not a false clean. It breaks a previously working default and leaves users the choice of turning the RT-003 guard off. The same failure already existed for `-typed ./...` at origin/main. The fix is to build the escape run with an output directory or `-o /dev/null`/`go build -gcflags=-m` without -o, and to add a multi-package test.

Evidence per ID
RT-003. Regression tests fail at origin/main (new test files copied in): TestStackAllocatedFilterAppliesToEveryPass and TestReuseDoesNotAddHeapAllocationRT003 (all 5 configurations: "a stack-allocated buffer must not be rewritten"). They pass at the head (internal/reuse ok 352s; cmd/golife RT003 tests PASS). The filter only judges constant lengths and declines when it finds no heap diagnostic in the range, so it errs toward declining. Generic variant g1 (Box[T], make([]T)) transforms or declines safely with identical output.

TR-004. TestTypedDeclinesLoopLocalType fails at main (site Transformed:true, build failed) and passes at the head. My variants, all with identical output and none transformed with a loop-local type:
- t1 generic local type using T: REJECTED local_type_declared_in_loop.
- t2 type in nested block: no site transformed.
- t3 local alias of a local type: REJECTED.
- t4 local type in a closure in the loop: no site.
- t5 type in switch case and if inside the loop: no site.
- t6 local wrapper in make([]W): REJECTED.
- t7 local type referencing an outer type: REJECTED.
Positive controls: g1 (type parameters), g2 (type declared before the loop in the function), g3 (type declared in the outer loop body, inner loop allocates) transform and keep identical output. I found no use form the whitelist wrongly treats as safe.

TR-006. TestCgoPackageDeclines fails at main and passes at the head.
- c1, cgo in a different file of the package: REJECTED cgo_package_overlay_unsupported, output identical.
- c2, `//go:build cgo` file with a `!cgo` fallback, CGO_ENABLED=1: REJECTED.
- c2 with CGO_ENABLED=0: TRANSFORMED, output identical (the package is plain Go there).
- c3, cgo in an imported package: the main package transforms with identical output, and the cgo package's own site is REJECTED.

Known-defect RT-001. TestKnownDefectRT001TypedSliceRetention skips by default. With ALLOY_KNOWN_DEFECTS=1 it fails: "idle heap MiB: rewritten [32 32 32] exceeds stock [0 0 0]". It asserts rewritten <= stock+1, which is the correct invariant.

CF-004. TestGoexitDeferredReadersSafeCF004 passes (42s), including both controls.

Shadowing. The shadow scan is package-wide and the scan of the generated text is positive. I appended a `copy := 1` or `new := 1` probe to kitchen, kitchen_generic and kitchen_localtype and ran with all passes: the rewrites still transform, the output is identical, and the rewritten text does not use copy or new.

Over-restriction. Rewrites of 11 bench programs under default and full flag sets were identical between main and the head. This is weak evidence, because those programs report few sites.

CI: `test` pass (7m43s), mergeable CLEAN. go vet is clean.

MERGE VERDICT: NOT VALID (REGRESSION: the default `golife reuse ./...` now exits 1 for multi-package programs because the escape run is now unconditional)
