# ARCH-003: analysis output is not deterministic (witness text)

Reproduce at pinned revision 8025452:

    go build -o /tmp/golife ./cmd/golife
    for i in 1 2; do /tmp/golife analyse -format=json ./cmd/golife > an$i.json; done
    diff an1.json an2.json | grep '^[<>]' | grep -v '"path"\|"detail"'   # empty: only witness text differs
    diff an1.json an2.json | grep -c '^<'

Observed: sha256 of three runs all differ; differing lines are only `path` / `detail`
witness strings (which first-found path / which SSA value is named). Same for
`golife reclaim -format=json ./internal/...`. regions/appends/slots on one package were stable.
Cause: flow.TraceFrom seeds its queue from a Go map (internal/flow/trace.go:164-167, comment at 168-169).
