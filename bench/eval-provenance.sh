#!/usr/bin/env bash
# Issue #77 evaluation. For each workload: an exact allocation profile, the
# source-level analyser's view of it (golife coverage: how many bytes it
# leaves unmatched), and golife provenance's view (helper attribution,
# ownership classes, and for provdecode shapes the heap walk), with the time
# the provenance run takes. Usage: bench/eval-provenance.sh [outdir]
set -euo pipefail
OUT="${1:-bench/results/provenance}"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"
BIN="$(mktemp -d)"
go build -o "$BIN/golife" ./cmd/golife
go build -o "$BIN/provdecode" ./bench/provdecode
mkdir -p "$OUT"
now() { date +%s.%N; }
for SHAPE in post populated ints optional; do
  D="$OUT/$SHAPE"; mkdir -p "$D"
  "$BIN/provdecode" -shape=$SHAPE -ops=2000 -memprofile="$BIN/$SHAPE.prof" -ownership-out="$D/walk.json"
  "$BIN/golife" coverage -profile="$BIN/$SHAPE.prof" -dir bench/provdecode . | grep -E '^(Profile|unmatched|  runtime|  other|Allocated-byte coverage)' | sed 's|Profile .*(|Profile (|' > "$D/coverage-baseline.txt"
  t0=$(now)
  "$BIN/golife" provenance -dir bench/provdecode -profile "$BIN/$SHAPE.prof" -retained "$D/walk.json" . > "$D/provenance.txt"
  t1=$(now)
  python3 -c "print(\"provenance seconds: %.2f\" % ($t1 - $t0))" > "$D/overhead.txt"
  "$BIN/golife" provenance -format=json -dir bench/provdecode -profile "$BIN/$SHAPE.prof" -retained "$D/walk.json" . > "$D/provenance.json"
done
declare -A OPS=([httpreq]=5000 [pprofparse]=1500 [jsondecode]=2000 [tmplrender]=2000 [cliparse]=2000)
for W in jsondecode pprofparse tmplrender cliparse httpreq; do
  D="$OUT/$W"; mkdir -p "$D"
  go build -o "$BIN/$W" "./bench/$W"
  "$BIN/$W" -mode=stock -ops="${OPS[$W]}" -seed=1 -memprofile="$BIN/$W.prof" >/dev/null
  "$BIN/golife" coverage -profile="$BIN/$W.prof" -dir "bench/$W" . | grep -E '^(Profile|unmatched|  runtime|  other|Allocated-byte coverage)' | sed 's|Profile .*(|Profile (|' > "$D/coverage-baseline.txt"
  t0=$(now)
  "$BIN/golife" provenance -dir "bench/$W" -profile "$BIN/$W.prof" -app-packages=main . > "$D/provenance.txt"
  t1=$(now)
  python3 -c "print(\"provenance seconds: %.2f\" % ($t1 - $t0))" > "$D/overhead.txt"
  "$BIN/golife" provenance -format=json -dir "bench/$W" -profile "$BIN/$W.prof" . > "$D/provenance.json"
done
echo "wrote $OUT"
