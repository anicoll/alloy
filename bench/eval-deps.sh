#!/usr/bin/env bash
# Issue #45 evaluation: for each workload, an exact allocation profile, then
# attribution, dependency classes / practical coverage at three scopes, and
# cold/warm summary timing. Usage: bench/eval-deps.sh [outdir]
set -euo pipefail
OUT="${1:-bench/results/deps}"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"
BIN="$(mktemp -d)"
go build -o "$BIN/golife" ./cmd/golife
declare -A OPS=([reusebuf]=5000 [httpreq]=5000 [compress]=3000 [pprofparse]=1500 [jsondecode]=2000 [slogbench]=2000 [tmplrender]=2000 [cliparse]=2000)
for W in ${WORKLOADS:-reusebuf httpreq compress pprofparse jsondecode slogbench tmplrender cliparse}; do
  D="$OUT/$W"; rm -f "$D/cache-timing.txt"; mkdir -p "$D"
  go build -o "$BIN/$W" "./bench/$W"
  MODE=stock
  "$BIN/$W" -mode=$MODE -ops="${OPS[$W]}" -seed=1 -memprofile="$BIN/$W.prof" -metrics-out="$BIN/$W.json" >/dev/null
  cp "$BIN/$W.json" "$D/metrics.json"
  "$BIN/golife" attribute -profile="$BIN/$W.prof" -dir "bench/$W" -top=6 . > "$D/attribution.txt"
  for SC in application dependencies all; do
    "$BIN/golife" depreport -profile="$BIN/$W.prof" -scope=$SC -dir "bench/$W" -top=5 . > "$D/depreport-$SC.txt"
  done
  "$BIN/golife" depreport -profile="$BIN/$W.prof" -scope=all -contracts=builtin -dir "bench/$W" -top=5 . > "$D/depreport-all-builtin.txt"
  "$BIN/golife" depreport -profile="$BIN/$W.prof" -scope=all -format=json -dir "bench/$W" -top=0 . > "$D/depreport-all.json"
  C="$BIN/cache-$W"
  for RUN in cold warm; do
    "$BIN/golife" summaries -scope=all -cache="$C" -dir "bench/$W" . | grep -E '^(scope|cache) ' | sed "s/^/$RUN: /" >> "$D/cache-timing.txt"
  done
done
