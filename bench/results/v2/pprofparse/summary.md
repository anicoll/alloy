# Paired trials: 12 pairs, order randomised (seed 1)

Go go1.27.5 linux/amd64, 6 CPUs (allowed 0-5), GOMAXPROCS="2" GOGC="" GOMEMLIMIT="", revision f8d0b451d95bba4b850974ff36610d2d66d0f17c

## B-tuned-gc vs A-stock (ratio = B-tuned-gc / A-stock; below 1 is lower)

| metric | median A-stock | median B-tuned-gc | median paired ratio | 95% CI |
|---|---:|---:|---:|---|
| cpu_ns_per_op | 913381.67 | 848380.00 | 0.928 | [0.926, 0.932] |
| wall_ns_per_op | 866173.53 | 823773.68 | 0.950 | [0.947, 0.955] |
| ops_per_sec | 1154.50 | 1213.93 | 1.053 | [1.047, 1.056] |
| p50_ns | 804708.50 | 781714.50 | 0.974 | [0.967, 0.976] |
| p99_ns | 1.351e+06 | 1.215e+06 | 0.919 | [0.902, 0.925] |
| p999_ns | 1.586e+06 | 1.472e+06 | 0.936 | [0.812, 1.010] |
| allocs_per_op | 6968.04 | 6968.04 | 1.000 | [1.000, 1.000] |
| bytes_per_op | 632743.65 | 632742.68 | 1.000 | [1.000, 1.000] |
| peak_rss_kb | 10364.00 | 22416.00 | 2.167 | [2.142, 2.186] |
| heap_inuse_bytes | 3.961e+06 | 8.454e+06 | 2.134 | [2.129, 2.233] |
| live_heap_bytes | 3.281e+06 | 7.721e+06 | 2.353 | [2.346, 2.446] |
| gc_cycles | 299.00 | 62.00 | 0.207 | [0.207, 0.207] |
| gc_pause_total_ns | 6.58e+06 | 1.879e+06 | 0.285 | [0.275, 0.292] |
| gc_cpu_sec | 0.07 | 0.02 | 0.223 | [0.218, 0.225] |

