# REPRO-CC-001: parent Done accepted as the child's join (own variant)
    go run ./cmd/golife analyse -dir docs/audit/testdata/REPRO-CC-001 .
Expected (fixed): site alloc1 is `unknown`. Observed at 8025452: `decision candidate, unique transfer`, `lifetime_safety=proven`,
`release after (*sync.WaitGroup).Wait(t2) (wait_join)`. Differs from CC-001: the reader is a 5M-iteration loop in `scan`, and `scan` forgets Done.
Note: the closure form (`go func(){...}()`) declines (`terminal_release_point`), so only the named-function shape is affected.
