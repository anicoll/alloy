Independent verification (round 3): PR #122 at 54b6830, go1.27.5.

Verdicts
- RT-003: VERIFIED-WITH-RESIDUAL (see residual; fails closed).
- TR-004, TR-006, RT-001 known-defect test, CF-004 pin, composed/shadow tests: VERIFIED (reuse code unchanged since rounds 1 and 2; the full cmd/golife package passes).

Round-2 regression: fixed. Library-only patterns work again.
- `cd a && reuse .` -> 2 sites reported, no error (a library with no main package).
- `cd a && reuse ./...` -> 4 sites (a and a/in), no error.
- `reuse ./a ./b` from the root -> 2 transformed (the 100000-byte makes) and 2 rejected as stack-kept (the 64-byte makes), correct.
- Second module, `cd p && reuse ./...` -> works. Root `./...` -> p and q each transformed.
- Round-1 repro (main plus cgo package, `./...`) -> 1 transformed, 1 rejected (cgo_package_overlay_unsupported).
- Same-named files a/x.go, b/x.go, a/in/x.go with a main at the root: each big make TRANSFORMED, each small make REJECTED stack-kept, in the correct package.
- Library not imported by the main (module with lib/ and cmd/app/, `./...`): lib gets diagnostics and both sites are reported. Because main exists, `-o <dir>/` is used and the library is still compiled with -m.

Attacks
- Main excluded by `//go:build ignore` and `_windows`, plus a lib: go list sees no main, so no -o, and the lib's big make is transformed, small rejected, correctly.
- Test-only package (only x_test.go) beside a lib: works, correct attribution.
- Empty match (`./nothing/...`): "golife reuse: load [./nothing/...]:" and an error, fail closed.
- `GOFLAGS=-tags=foo -mod=mod`: correct attribution. `GOFLAGS=-json`: error "go list -f cannot be used with -json", fail closed (this is the intended list-failure path).
- A `_test` main was not separately exercised.

Residual (RT-003, fails closed, misleading reason)
Attribution depends on the Go build cache. Go replays cached -m output with paths relative to the cwd of the build that populated the cache. With a fresh GOCACHE, first run `golife reuse ./...` at the module root, then `cd a && golife reuse .`: the 100000-byte make (`escapes to heap`) is REJECTED with "the compiler already keeps this allocation off the heap", because the replayed path "a/x.go" resolves to a/a/x.go, no heap diagnostic matches, and the site is treated as stack. The result is stable on re-runs, and `go build -gcflags=-m .` from a/ itself prints ./x.go. It never transforms a stack allocation. It only loses a gain and gives the wrong reason. The same cache effect existed for `-typed` at origin/main, and the default now exposes it. A fix is to add `-a` to the escape run, or to resolve diagnostic paths against the module root as well as Options.Dir.

Other checks
- `go test -p 2 ./cmd/golife`: ok, 456s.
- CI `test`: pass (10m27s). Mergeable: MERGEABLE, CLEAN.

MERGE VERDICT: VALID
