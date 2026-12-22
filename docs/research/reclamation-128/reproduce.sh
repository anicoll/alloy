#!/usr/bin/env bash
# Issue #128: deterministic reclamation feasibility over nine development
# workloads: every program in bench/ that runs its loop through
# bench/internal/measure and so writes the exact profile, runtime totals and
# collector figures this needs. Analysis only.
#
# Holdouts are NOT used. The frozen holdout v2 (bench/holdout-v2, #119) may
# not be given to golife before Phase B. Holdout v1 (jsonparse, mutablecache)
# has no -memprofile, -metrics-out, -ops or -seed; see README.md section 6.
#
# usage: docs/research/reclamation-128/reproduce.sh [outdir]
#   GOLIFE=path   use a built golife instead of building ./cmd/golife
#   SCOPES="application all"   analysis scopes
#   WORKLOADS="reusebuf ..."   subset of the workloads
# Run from the repository root. Per workload it writes
#   W.metrics.json   runtime totals of the profiled run
#   W.run.json       one ordinary run: GC cycles, GC CPU, scannable space, heap at end
#   SCOPE/W.{json,txt}   (json reduced by compact.py; KEEP_FULL=1 keeps the full
#                    report, up to about 30 MB each) golife coverage -reclamation (application: the
#                    workload's own package; all: every dependency, the
#                    standard library included)
# and summarise.py renders SCOPE/summary.md.
set -euo pipefail
OUT=${1:-docs/research/reclamation-128/results}
SCOPES=${SCOPES:-application all}
WORKLOADS=${WORKLOADS:-reusebuf httpreq compress pprofparse jsondecode slogbench tmplrender cliparse typedreuse}
BIN=$(mktemp -d)
trap 'rm -rf "$BIN"' EXIT
mkdir -p "$OUT"
if [ -z "${GOLIFE:-}" ]; then
  go build -o "$BIN/golife" ./cmd/golife
  GOLIFE="$BIN/golife"
fi
declare -A OPS=([reusebuf]=5000 [httpreq]=5000 [compress]=3000 [pprofparse]=1500 [jsondecode]=2000 [slogbench]=2000 [tmplrender]=2000 [cliparse]=2000 [typedreuse]=2000)
for W in $WORKLOADS; do
  go build -o "$BIN/$W" "./bench/$W"
  "$BIN/$W" -mode=stock -ops="${OPS[$W]}" -seed=1 -memprofile="$BIN/$W.prof" -metrics-out="$OUT/$W.metrics.json" >/dev/null
  "$BIN/$W" -mode=stock -ops="${OPS[$W]}" -seed=1 > "$OUT/$W.run.json"
  for SC in $SCOPES; do
    mkdir -p "$OUT/$SC"
    for F in text json; do
      EXT=json; [ $F = text ] && EXT=txt
      "$GOLIFE" coverage -reclamation -scope="$SC" -escape=auto -profile="$BIN/$W.prof" -runtime-metrics="$OUT/$W.metrics.json" -format=$F -dir "bench/$W" . > "$OUT/$SC/$W.full.$EXT" &
    done
    wait -n; wait -n
    mv "$OUT/$SC/$W.full.txt" "$OUT/$SC/$W.txt"
    python3 docs/research/reclamation-128/compact.py < "$OUT/$SC/$W.full.json" > "$OUT/$SC/$W.json"
    [ -n "${KEEP_FULL:-}" ] || rm "$OUT/$SC/$W.full.json"
  done
  echo "$W done"
done
# Reports must not carry this machine's paths. In `all` scope that includes
# the standard library's, under GOROOT, and other modules', under GOMODCACHE.
# GOROOT goes first: a downloaded toolchain lives inside the module cache.
GOROOT_DIR=$(go env GOROOT)
MODCACHE_DIR=$(go env GOMODCACHE)
for SC in $SCOPES; do
  sed -i -e "s#$BIN/##g" -e "s#$PWD/##g" -e "s#$GOROOT_DIR/##g" -e "s#$MODCACHE_DIR/##g" -e "s#$(cd "$OUT" && pwd)/##g" "$OUT/$SC"/*.txt "$OUT/$SC"/*.json
done
for SC in $SCOPES; do
  python3 docs/research/reclamation-128/summarise.py "$OUT/$SC" > "$OUT/$SC/summary.md"
done
