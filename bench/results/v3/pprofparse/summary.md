# Paired trials: 10 pairs, order randomised (seed 1)

Go go1.27.5 linux/amd64, 6 CPUs (allowed 0-5), GOMAXPROCS="2" GOGC="" GOMEMLIMIT="", revision d2b92ad718eaf99c187f1747db4163ca46b86d5c

## B-tuned-gc vs A-stock (ratio = B-tuned-gc / A-stock; below 1 is lower)

| metric | median A-stock | median B-tuned-gc | median paired ratio | 95% CI |
|---|---:|---:|---:|---|
| cpu_ns_per_op | 937721.67 | 870710.33 | 0.936 | [0.932, 0.941] |
| wall_ns_per_op | 891335.40 | 845428.44 | 0.960 | [0.953, 0.964] |
| ops_per_sec | 1121.93 | 1182.83 | 1.041 | [1.037, 1.049] |
| p50_ns | 828784.50 | 797319.00 | 0.978 | [0.967, 0.986] |
| p99_ns | 1.393e+06 | 1.284e+06 | 0.931 | [0.864, 0.987] |
| p999_ns | 1.595e+06 | 1.636e+06 | 1.019 | [0.898, 1.119] |
| allocs_per_op | 6968.04 | 6968.04 | 1.000 | [1.000, 1.000] |
| bytes_per_op | 632743.64 | 632742.65 | 1.000 | [1.000, 1.000] |
| peak_rss_kb | 10450.00 | 22172.00 | 2.134 | [2.095, 2.143] |
| heap_inuse_bytes | 3.965e+06 | 8.458e+06 | 2.134 | [2.120, 2.222] |
| live_heap_bytes | 3.286e+06 | 7.721e+06 | 2.353 | [2.347, 2.443] |
| gc_cycles | 299.00 | 62.00 | 0.207 | [0.207, 0.207] |
| gc_pause_total_ns | 6.87e+06 | 1.927e+06 | 0.292 | [0.270, 0.304] |
| gc_cpu_sec | 0.07 | 0.02 | 0.226 | [0.220, 0.229] |

