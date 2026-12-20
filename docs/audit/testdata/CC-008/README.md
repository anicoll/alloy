# CC-008: synchronization the native runtime has no event for (under-ordering)

Each subdirectory is a correctly synchronized program. Run:

    go run ./cmd/golife run -shadow=native -dir docs/audit/testdata/CC-008/<name> .

Every one reports unsynchronized_release (a false positive); only select is announced as a gap, none of these is. Names: unbuffered_recv_before_send, waitgroup_go, atomic, context, defer_close, expr_receive, waitgroup_pointer_param.
