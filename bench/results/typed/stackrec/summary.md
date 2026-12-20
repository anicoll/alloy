# Paired trials: 10 pairs, order randomised (seed 1)

Go go1.27.5 linux/amd64, 6 CPUs (allowed 0-5), GOMAXPROCS="" GOGC="" GOMEMLIMIT="", revision e5450b3a101e8c40028e1bfb90431adf89381405

## B-tuned-gc vs A-stock (ratio = B-tuned-gc / A-stock; below 1 is lower)

| metric | median A-stock | median B-tuned-gc | median paired ratio | 95% CI |
|---|---:|---:|---:|---|
| cpu_ns_per_op | 338.25 | 374.50 | 1.088 | [0.956, 1.286] |
| wall_ns_per_op | 338.09 | 363.89 | 1.095 | [0.946, 1.238] |
| ops_per_sec | 2.969e+06 | 2.749e+06 | 0.915 | [0.803, 1.062] |
| p50_ns | 250.00 | 264.00 | 0.998 | [0.917, 1.138] |
| p99_ns | 344.00 | 349.50 | 1.095 | [0.997, 1.232] |
| p999_ns | 13252.50 | 14711.50 | 1.098 | [1.050, 20.497] |
| allocs_per_op | 0.03 | 0.03 | 1.000 | [1.000, 1.000] |
| bytes_per_op | 4.80 | 4.80 | 1.000 | [1.000, 1.000] |
| peak_rss_kb | 4012.00 | 4140.00 | 1.000 | [0.972, 1.028] |
| heap_inuse_bytes | 524288.00 | 573440.00 | 1.028 | [1.000, 1.163] |
| live_heap_bytes | 210312.00 | 210312.00 | 1.000 | [1.000, 1.000] |
| gc_cycles | 0.00 | 0.00 | 0.000 | [0.000, 0.000] |
| gc_pause_total_ns | 0.00 | 0.00 | 0.000 | [0.000, 0.000] |
| gc_cpu_sec | 0.00 | 0.00 | 0.000 | [0.000, 0.000] |
| gc_scan_bytes | 160.00 | 160.00 | 1.000 | [1.000, 1.000] |

## G-forced vs A-stock (ratio = G-forced / A-stock; below 1 is lower)

| metric | median A-stock | median G-forced | median paired ratio | 95% CI |
|---|---:|---:|---:|---|
| cpu_ns_per_op | 338.25 | 340.50 | 1.022 | [0.893, 1.175] |
| wall_ns_per_op | 338.09 | 338.55 | 1.015 | [0.874, 1.182] |
| ops_per_sec | 2.969e+06 | 2.954e+06 | 0.986 | [0.858, 1.144] |
| p50_ns | 250.00 | 247.50 | 0.990 | [0.876, 1.016] |
| p99_ns | 344.00 | 344.50 | 1.025 | [0.967, 1.084] |
| p999_ns | 13252.50 | 14173.00 | 0.973 | [0.320, 12.448] |
| allocs_per_op | 0.03 | 0.03 | 1.000 | [1.000, 1.000] |
| bytes_per_op | 4.80 | 4.80 | 1.000 | [1.000, 1.000] |
| peak_rss_kb | 4012.00 | 4140.00 | 1.000 | [0.972, 1.030] |
| heap_inuse_bytes | 524288.00 | 524288.00 | 1.000 | [0.927, 1.154] |
| live_heap_bytes | 210312.00 | 210312.00 | 1.000 | [1.000, 1.000] |
| gc_cycles | 0.00 | 0.00 | 0.000 | [0.000, 0.000] |
| gc_pause_total_ns | 0.00 | 0.00 | 0.000 | [0.000, 0.000] |
| gc_cpu_sec | 0.00 | 0.00 | 0.000 | [0.000, 0.000] |
| gc_scan_bytes | 160.00 | 160.00 | 1.000 | [1.000, 1.000] |

