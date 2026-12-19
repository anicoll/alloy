#!/usr/bin/env bash
# Reproduces the issue #20 measurements for one workload.
#
#   bench/reproduce.sh <workload> [pairs] [outdir]
#
# Baselines (issue #20 §5), all on the same corpus, seed and ops:
#   A stock       the workload as written
#   B tuned-gc    stock with GOGC=${TUNED_GOGC:-400}
#   C hand-reuse  the manual optimisation (workloads that have one)
#   D analysis    `golife coverage` over an exact allocation profile
#   E generated   the stock source rewritten by `golife reuse` (only when it
#                 rewrote at least one site; otherwise it equals A)
#
# Pin the environment first, e.g. GOMAXPROCS=2. Outputs: summary.md (paired
# ratios), raw.json (every run + environment), coverage.txt, reuse-report.txt.
set -euo pipefail
W="${1:?workload (reusebuf|httpreq|compress|pprofparse|...)}"
PAIRS="${2:-10}"
OUT="${3:-$(mktemp -d)}"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
mkdir -p "$OUT"
cd "$ROOT"
OPS="${OPS:-20000}"
SEED="${SEED:-1}"
# e.g. REUSE_FLAGS=-trust-io-contract (the io no-retain contract is an assumption)
REUSE_FLAGS="${REUSE_FLAGS:-}"
ARGS="-ops=$OPS -seed=$SEED"

go build -o "$OUT/golife" ./cmd/golife
go build -o "$OUT/stock" "./bench/$W"

# D: analysis (exact allocation profile of a separate run, then coverage).
"$OUT/stock" -mode=stock -ops=2000 -seed="$SEED" -memprofile="$OUT/mem.prof" -metrics-out="$OUT/metrics.json"
"$OUT/golife" coverage -transform $REUSE_FLAGS -escape=auto -profile="$OUT/mem.prof" -runtime-metrics="$OUT/metrics.json" -dir "bench/$W" . > "$OUT/coverage.txt"
"$OUT/golife" coverage -transform $REUSE_FLAGS -escape=auto -profile="$OUT/mem.prof" -runtime-metrics="$OUT/metrics.json" -format=json -dir "bench/$W" . > "$OUT/coverage.json"

# E: generated.
"$OUT/golife" reuse $REUSE_FLAGS -dir "bench/$W" -out "$OUT/gen" . | tee "$OUT/reuse-report.txt"
CONFIGS=(-config "A-stock=$OUT/stock -mode=stock $ARGS" -config "B-tuned-gc=env GOGC=${TUNED_GOGC:-400} $OUT/stock -mode=stock $ARGS")
if [ -f "$OUT/gen/overlay.json" ]; then
  go build -overlay "$OUT/gen/overlay.json" -o "$OUT/generated" "./bench/$W"
  CONFIGS+=(-config "E-generated=$OUT/generated -mode=stock $ARGS")
fi
if grep -q 'case "hand-reuse"' "bench/$W/main.go"; then
  CONFIGS+=(-config "C-hand-reuse=$OUT/stock -mode=hand-reuse $ARGS")
fi

go run ./bench/pair -pairs "$PAIRS" -seed "$SEED" -out "$OUT/raw.json" "${CONFIGS[@]}" | tee "$OUT/summary.md"
echo "outputs in $OUT" >&2
