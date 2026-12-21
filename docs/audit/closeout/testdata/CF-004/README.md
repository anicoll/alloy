# CF-004: runtime.Goexit with deferred readers of a released allocation (REFUTED at 1f7260d)

Run `golife analyse`, `golife reuse -typed -growth -slots -regions`, `golife reclaim -all`, `golife run -shadow=native` and `golife verify -differential` with `-dir` set to each directory. Results are in ../../counterexamples.md section 2.

- `unsafe_order/`: the reader is deferred first (runs last) and `wg.Done` second, so Done fires before the read. Violating.
- `safe_order/`: positive control, Done runs after the reader.
- `goexit_helper/`: Goexit in a helper skips the straight-line read; positive control.
- `defer_arg_loop/`: per-iteration buffer passed as a deferred call argument (no closure capture), goroutine ends in Goexit. Violating for any reuse or release.
- `released_reader/`: single-goroutine deferred reader ended by Goexit.

Status: REFUTED; safe behaviour pinned by `TestGoexitDeferredReadersSafeCF004` (cmd/golife).
