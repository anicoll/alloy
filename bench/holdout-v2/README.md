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
