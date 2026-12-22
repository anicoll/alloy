# Holdout v2

Frozen evaluation corpus for anicoll/alloy#119, the performance gate of
[`docs/audit/decision.md`](../../docs/audit/decision.md) section 6.
[`manifest.json`](manifest.json) is the authoritative record;
[`PROTOCOL.md`](PROTOCOL.md) pre-registers the method. No Alloy results for
these workloads existed when this directory was committed.

**Do not tune Alloy against these workloads.** Do not run `golife` or `alloy`
on them before the final evaluation of Phase B.

| Workload | Category | Upstream | Operation |
|---|---|---|---|
| `dns` | networking/protocol | miekg/dns v1.1.74 | answer a batch of 32 DNS queries |
| `protobuf` | serialization/data | protobuf v1.36.12 | decode, edit, encode one descriptor |
| `markdown` | document parsing | goldmark v1.8.8 | render one document to HTML |
| `logging` | logging/repeated processing | zap v1.28.0 | write 50 structured access-log lines |

The upstream libraries are unmodified. The code in each `work.go` was written
for this holdout, following each library's ordinary documented usage.

## Running

Each workload is its own Go module, so `go test ./...` and `go vet ./...` at
the repository root do not include it.

```sh
cd bench/holdout-v2/dns        # or protobuf, markdown, logging
go test ./...                  # pins dataset hashes and output checksum
GOMAXPROCS=4 CGO_ENABLED=0 go run -trimpath -pgo=off . -mode=stock   # or -mode=hand
```

A runner prints one JSON object: output checksum, ops, wall and CPU time,
CPU/op, p50/p90/p99/p99.9 latency per operation, allocations and bytes per
operation, peak RSS, live heap after a final collection, GC cycles and GC CPU.
Latencies come from a log-linear histogram with buckets under 0.8% wide.
`harness/` is the shared measurement module and is not a transformation target.

`go run ./gen`, from a workload directory, regenerates its dataset (`markdown`
has no generator; its corpus is copied from pinned upstream modules).

## Sessions

`runner/` implements [`PROTOCOL.md`](PROTOCOL.md). Run it from the repository
root. Build it first: an evidence session refuses to start while a `go`
process is running.

```sh
go build -o /tmp/runner ./bench/holdout-v2/runner
/tmp/runner session -n 1 -alloy-dir ../alloy-pinned -alloy-revision <full sha> \
    -work ~/holdout/s1 -out ~/holdout/session1.json
# reboot
/tmp/runner session -n 2 ... -work ~/holdout/s2 -out ~/holdout/session2.json
/tmp/runner analyse ~/holdout/session1.json ~/holdout/session2.json
```

Build the runner from the clean corpus checkout: an evidence session refuses
unless the commit stamped into the binary is that checkout's HEAD. Pass any
void session to `analyse` too; its timings are ignored and its correctness
failures count.

`-alloy-dir` is a clean checkout of the pinned Phase B commit, which must be on
`origin/main`. `-work` keeps the sources, binaries and golife reports; it must
be empty, and should not be under `/tmp`, which a reboot clears. `raw.json` is
rewritten after every block and never overwrites an earlier file.

`-dry-run` works on a loaded machine. It is **not evidence**: it records unmet
preconditions instead of refusing, does not wait for an idle machine, runs two
blocks and never yields a verdict. On this corpus it also skips E and never
runs golife. To exercise the whole pipeline use the synthetic workload:

```sh
/tmp/runner session -dry-run -out /tmp/smoke.json \
    -manifest bench/holdout-v2/runner/testdata/synthetic/manifest.json \
    -harness bench/holdout-v2/harness
```

Choices the runner makes where the protocol is silent: a workload stops being
scheduled after its first correctness failure (it cannot pass); "lies outside
0.95 to 1.05" flags an A'/A interval that extends beyond either end; a p99,
CPU or RSS rule needs 20 valid blocks. Candidate and transformed bytes need
allocation profiles and are not measured by the runner; it reports eliminated
bytes (A minus E) only. Symbol and machine-code comparison is manual.
