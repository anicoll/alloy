# PERF-001: "transformed bytes" is not "eliminated bytes"

Pinned revision 8025452171bfa6b3796b8d2863ad3d8c2b9d7dfc, go1.27.5 linux/amd64.

Reproduce (about 90 s, native verification skipped with NATIVE_TIMEOUT=1):

    GOMAXPROCS=2 OPS=3000 REUSE_FLAGS=-trust-io-contract NATIVE_TIMEOUT=1 \
      bench/reproduce.sh compress 10 /tmp/out-compress
    grep -E 'Transformed-byte|automatically_optimised' /tmp/out-compress/coverage.txt
    python3 -c "import json;d=json.load(open('/tmp/out-compress/raw.json'));..."   # or read summary.md

Observed (data in ../perf/compress/ and ../perf/analysis-paired.txt):

| workload | transformed-byte share (coverage, stock profile) | bytes/op, generated / stock (paired) | bytes actually eliminated |
|---|---:|---:|---:|
| reusebuf | 99.97% | 0.116 | 88.4% |
| httpreq | 60.8% | 0.586 | 41.4% |
| compress | 99.5% | 0.556 | 44.4% |

Cause for compress: `perf/compress/generated_main.go.txt` line 16-19 declares `alloyReuseStorage`
inside `compress()`, which is called once per operation, so storage is hoisted out of the block loop
only, not out of the operation loop. Each operation still allocates (allocs/op 4.0 -> 2.0). The
coverage "transformed" category counts every profiled byte of a rewritten site, whatever the rewrite
retains.
