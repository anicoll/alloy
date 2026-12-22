#!/usr/bin/env bash
# Issue #128: deterministic reclamation feasibility over the development
# workloads. Analysis only. The frozen holdout v2 (bench/holdout-v2, #119) is
# NOT used: its protocol forbids running golife on it before Phase B.
#
# usage: docs/research/reclamation-128/reproduce.sh [outdir]
# Run from the repository root. Writes, per workload, an exact (rate 1)
# allocation profile, runtime totals and `golife coverage -reclamation`
# in text and JSON at two analysis scopes (application: the workload's own
# package; all: every dependency, the standard library included), then
# summarise.py renders the tables in results/<scope>/summary.md.
set -euo pipefail
OUT=${1:-docs/research/reclamation-128/results}
BIN=$(mktemp -d)
trap 'rm -rf "$BIN"' EXIT
mkdir -p "$OUT"
go build -o "$BIN/golife" ./cmd/golife
declare -A OPS=([reusebuf]=5000 [httpreq]=5000 [compress]=3000 [pprofparse]=1500 [jsondecode]=2000 [slogbench]=2000 [tmplrender]=2000 [cliparse]=2000 [typedreuse]=2000)
for W in reusebuf httpreq compress pprofparse jsondecode slogbench tmplrender cliparse typedreuse; do
  go build -o "$BIN/$W" "./bench/$W"
  "$BIN/$W" -mode=stock -ops="${OPS[$W]}" -seed=1 -memprofile="$BIN/$W.prof" -metrics-out="$OUT/$W.metrics.json" >/dev/null
  for SC in application all; do
    mkdir -p "$OUT/$SC"
    "$BIN/golife" coverage -reclamation -scope=$SC -escape=auto -profile="$BIN/$W.prof" -runtime-metrics="$OUT/$W.metrics.json" -dir "bench/$W" . > "$OUT/$SC/$W.txt"
    "$BIN/golife" coverage -reclamation -scope=$SC -escape=auto -profile="$BIN/$W.prof" -runtime-metrics="$OUT/$W.metrics.json" -format=json -dir "bench/$W" . > "$OUT/$SC/$W.json"
  done
  echo "$W done"
done
for SC in application all; do
  python3 docs/research/reclamation-128/summarise.py "$OUT/$SC" > "$OUT/$SC/summary.md"
done
