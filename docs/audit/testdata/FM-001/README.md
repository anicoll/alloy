# FM-001: legacy reuse engine accepts go/defer call arguments

Pinned revision 8025452171bfa6b3796b8d2863ad3d8c2b9d7dfc. Run from the repo root:

    go build -o /tmp/golife ./cmd/golife
    D=docs/audit/testdata/FM-001/goroutine   # or .../defer
    go run ./$D                                   # stock
    /tmp/golife reuse -engine=plan   -dir . ./$D  # REJECTED (alias passed to a goroutine / deferred call)
    mkdir -p /tmp/o && /tmp/golife reuse -engine=legacy -dir . -out /tmp/o ./$D   # TRANSFORMED
    go run -overlay /tmp/o/overlay.json ./$D      # transformed

Observed:
- goroutine: stock `[1 2 3 4 5 6 7 8]`, legacy-transformed `[8 8 8 8 8 8 8 8]`
- defer: stock `end 3 2 1`, legacy-transformed `end 3 3 3`
Default `-engine=plan` rejects both. `golife coverage -transform` uses the legacy engine (internal/coverage/coverage.go:374).
