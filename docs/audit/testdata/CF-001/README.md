    /tmp/golife run -shadow=native -dir docs/audit/testdata/CF-001/noinline .
Observed: `golife run -shadow=native: build failed: exit status 1 ... ./instrumented_0.go:6:3: misplaced compiler directive`.
(Loud failure, not unsound; native verification unavailable for any program using //go:noinline etc.)
