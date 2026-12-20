# BASE-008 reproducer

`reproduce.sh` runs `golife run -shadow=native` on `testdata/adversarial/channel_signal_class` 480 times
(8 concurrent loops x 60, `GOMAXPROCS=8`) at revision 8025452.

Observed at the pinned revision (load average about 20, 6 cores): 10 of 480 runs (about 2%) report
`outstanding_release` and `unsynchronized_release` and **no** `use_after_free`
(an earlier 240-run batch gave 4 of 240). `missed-run-output.txt` is one such run.
In a passing run the worker's release (`channel_signal_class.go:28`, the scope-exit release placed after
`close(finished)` at line 27) executes before main's access at line 44. In a missing run main's access at line 44
runs first, so the same instrumented release is reported as `unsynchronized_release` instead.
