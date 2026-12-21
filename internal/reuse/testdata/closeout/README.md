# Closeout fixtures (#92)

Used by `internal/reuse/closeout_test.go`. The audit reproducers themselves stay in
`docs/audit/closeout/testdata/<ID>/`; those tests read them from there.

| Fixture | Finding / gap | Status | Test |
|---|---|---|---|
| `kitchen/` | composed passes (typed+growth, typed+slots, typed+regions, all flags) | regression, correct behaviour | `TestCloseoutComposedPasses` |
| `kitchen_multifile/` | multi-file packages for typed, growth, slots, regions | regression | `TestCloseoutComposedPasses` |
| `kitchen_generic/` | generics for typed, growth, slots, regions | regression | `TestCloseoutComposedPasses` |
| `kitchen_localtype/` | loop-local types for every pass (TR-004) | contained: typed declines `local_type_declared_in_loop`, other passes unaffected | `TestCloseoutComposedPasses` |
| `kitchen/` + a local `len`, `copy`, `nil`, `clear`, `new`, `make` or `cap` | shadowed predeclared names | regression | `TestCloseoutShadowedPredeclared` |
| `../../../docs/audit/closeout/testdata/TR-004` | TR-004 | contained | `TestTypedDeclinesLoopLocalType` |
| `../../../docs/audit/closeout/testdata/RT-003` | RT-003 | contained (stack filter in every pass) | `TestStackAllocatedFilterAppliesToEveryPass` |
| `../../../docs/audit/closeout/testdata/TR-006/{cgo,control_no_cgo}` | TR-006 | contained (cgo packages decline); skipped when cgo or a C compiler is missing | `TestCgoPackageDeclines` |
