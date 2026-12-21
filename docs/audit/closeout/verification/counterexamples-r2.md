Independent verification (round 2): PR #122 at 09f5db6, go1.27.5.

Verdicts
- RT-003: REGRESSION (narrowed, not gone). Multi-package patterns containing a main package now work and attribute correctly. A library-only pattern now fails.
- TR-004, TR-006, RT-001 known-defect test, CF-004 pin, composed and shadow tests: still VERIFIED. The TR-004, TR-006 and shadowing code is unchanged since round 1, and the full cmd/golife package passes.

New defect (REGRESSION)
The new `-o <tmpdir>/` makes `go build` require a main package: "go: no main packages to build". A pattern with only library packages now exits 1 by default.
Reproducer: module mp with libraries a/ and b/ (a/in nested), each with a `make([]byte, 100000)` loop and no main package.
- origin/main: `cd a && golife reuse -out o .` -> "2 transformed"; `./...` -> "4 transformed"; `golife reuse ./a ./b` from the module root -> "4 transformed".
- round-1 head: the same three commands also succeed.
- 09f5db6: all three fail with "golife reuse: compiler escape run: exit status 1: go: no main packages to build". `cd p && golife reuse ./...` in a second module fails the same way.
- `-typed-escape=false` works.
Analysing a library (even a single package `.`) is a primary use, and it worked at origin/main. It is a loud failure, not a false clean. A fix that takes `go build -gcflags=-m` with no `-o` for non-main, or `go vet`/`go build -o /dev/null`-style discard, would cover both.

Round-1 repro (main plus second package, `./...`): fixed. 1 transformed (main.go) and 1 rejected (cg, cgo_package_overlay_unsupported).

Path-handling attacks, in a module that has a main package
- a/x.go, b/x.go and a/in/x.go (same base name), `./...` from the root: each package's 100000-byte make is TRANSFORMED (heap) and each 64-byte make is REJECTED as stack-kept, attributed to the correct package directory.
- `./...` from a sub-directory with main elsewhere: not reachable, since the pattern then has no main package (the defect above).
- replace-directive package ext containing a generic `Gen[T]`, instantiated from main: not in the analysed set (outside the module), so it is untouched.
- `//go:build linux` p/x.go beside `//go:build windows` p/x_win.go: only the linux file is analysed and transformed. Identical q/x.go is attributed separately.
- Vendored packages were not exercised.

Other checks
- The cmd/golife package passes in full: `go test -p 2 ./cmd/golife` -> ok, 438.5s.
- CI `test`: pass (6m58s). mergeStateStatus was BLOCKED when I first looked, with mergeable MERGEABLE (mergeStateStatus not re-checked after CI passed).

MERGE VERDICT: NOT VALID (REGRESSION: library-only package patterns, including a single non-main package, now exit 1 with "no main packages to build" because of the new -o directory)
