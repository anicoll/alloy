# Paired trials: 20 pairs, order randomised (seed 1)

Go go1.27.5 linux/amd64, 6 CPUs (allowed 0-5), GOMAXPROCS="2" GOGC="" GOMEMLIMIT="", revision 8025452171bfa6b3796b8d2863ad3d8c2b9d7dfc

## C-hand vs A-stock (ratio = C-hand / A-stock; below 1 is lower)

| metric | median A-stock | median C-hand | median paired ratio | 95% CI |
|---|---:|---:|---:|---|
| cpu_ns_per_op | 1.275e+06 | 1.168e+06 | 0.915 | [0.911, 0.917] |
| wall_ns_per_op | 1.255e+06 | 1.164e+06 | 0.927 | [0.921, 0.928] |
| ops_per_sec | 796.57 | 859.21 | 1.079 | [1.077, 1.085] |
| p50_ns | 1.198e+06 | 1.117e+06 | 0.927 | [0.923, 0.936] |
| p99_ns | 1.818e+06 | 1.692e+06 | 0.927 | [0.904, 0.939] |
| p999_ns | 2.135e+06 | 2.026e+06 | 0.933 | [0.873, 0.972] |
| allocs_per_op | 5100.27 | 4407.07 | 0.864 | [0.864, 0.864] |
| bytes_per_op | 347247.84 | 71596.92 | 0.206 | [0.206, 0.206] |
| peak_rss_kb | 9454.00 | 9262.00 | 0.976 | [0.956, 0.984] |
| heap_inuse_bytes | 2.318e+06 | 3.699e+06 | 1.641 | [1.130, 2.407] |
| live_heap_bytes | 1.821e+06 | 3.211e+06 | 1.805 | [1.133, 3.000] |
| gc_cycles | 193.00 | 38.00 | 0.197 | [0.196, 0.197] |
| gc_pause_total_ns | 4.695e+06 | 988958.50 | 0.209 | [0.204, 0.215] |
| gc_cpu_sec | 0.03 | 0.006578 | 0.210 | [0.201, 0.213] |
| gc_scan_bytes | 1.475e+06 | 1.391e+06 | 0.966 | [0.587, 1.702] |

## E-generated vs A-stock (ratio = E-generated / A-stock; below 1 is lower)

| metric | median A-stock | median E-generated | median paired ratio | 95% CI |
|---|---:|---:|---:|---|
| cpu_ns_per_op | 1.275e+06 | 1.166e+06 | 0.915 | [0.911, 0.920] |
| wall_ns_per_op | 1.255e+06 | 1.163e+06 | 0.926 | [0.923, 0.931] |
| ops_per_sec | 796.57 | 859.85 | 1.080 | [1.075, 1.084] |
| p50_ns | 1.198e+06 | 1.113e+06 | 0.927 | [0.926, 0.936] |
| p99_ns | 1.818e+06 | 1.664e+06 | 0.916 | [0.901, 0.944] |
| p999_ns | 2.135e+06 | 2.047e+06 | 0.977 | [0.857, 1.009] |
| allocs_per_op | 5100.27 | 4407.07 | 0.864 | [0.864, 0.864] |
| bytes_per_op | 347247.84 | 71596.85 | 0.206 | [0.206, 0.206] |
| peak_rss_kb | 9454.00 | 9198.00 | 0.970 | [0.965, 0.987] |
| heap_inuse_bytes | 2.318e+06 | 3.686e+06 | 1.558 | [1.127, 2.423] |
| live_heap_bytes | 1.821e+06 | 3.202e+06 | 1.763 | [1.129, 2.977] |
| gc_cycles | 193.00 | 38.00 | 0.197 | [0.196, 0.197] |
| gc_pause_total_ns | 4.695e+06 | 981096.00 | 0.210 | [0.203, 0.212] |
| gc_cpu_sec | 0.03 | 0.006636 | 0.210 | [0.202, 0.216] |
| gc_scan_bytes | 1.475e+06 | 1.385e+06 | 0.944 | [0.584, 1.694] |

