# REPRO-BASE-008: channel_signal_class is schedule-dependent because the instrumented release follows close(finished)
    go run ./docs/audit/testdata/REPRO-BASE-008/instrument testdata/adversarial/channel_signal_class/channel_signal_class.go > main.go
    # put main.go in a module that `replace`s github.com/anicoll/alloy with the repo, go build, then run it many times:
    ALLOY_PERTURB_SEED=1 ./inst      # outcomes vary: use_after_free / unsynchronized_release / outstanding_release
`fixed/` moves close(finished) after worker() returns: 600/600 use_after_free under perturbation.
