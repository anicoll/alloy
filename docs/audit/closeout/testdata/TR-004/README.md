# TR-004: a type declared inside the loop body is hoisted out of scope, yet the site is reported TRANSFORMED (UNRESOLVED, P2)

Reduced so that it fails under the DEFAULT `-typed` (the audit's fixture needed `-typed-escape=false`): `Loc` has a 128 KiB array, so the compiler heap-allocates it and the stack filter does not decline it. Observed at 1f7260d:

    docs/audit/testdata/_storage-transform-runtime-harness.sh docs/audit/closeout/testdata/TR-004 -typed

    golife exit: 0
    TRANSFORMED main.go:14:3 in localType (l): buffer reused across iterations
    0_main.go:8:15: undefined: Loc
    REWRITTEN PROGRAM DOES NOT BUILD

Invariant: a reported TRANSFORMED site yields a program that compiles and behaves identically. The failure is loud (build error), not a miscompile; the defect is the false report with exit status 0 (see also B10).

Status after the closeout fix: CONTAINED (typed declines `local_type_declared_in_loop`). Regression: `TestTypedDeclinesLoopLocalType` (internal/reuse).
