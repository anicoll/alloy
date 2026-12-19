#!/usr/bin/env bash
# Reproduces the issue #20 backend-example measurements.
#
#   bench/reusebuf/reproduce.sh [pairs] [outdir]
#
# Configurations (all the same corpus and seed):
#   stock       the workload as written
#   generated   the same source rewritten by `golife reuse`, built with -overlay
#   hand-reuse  the manual optimisation (-mode=hand-reuse)
#
# Pin the environment before running, e.g. GOMAXPROCS=2 GOGC=100.
set -euo pipefail
PAIRS="${1:-10}"
OUT="${2:-$(mktemp -d)}"
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
mkdir -p "$OUT"
cd "$ROOT"

now() { date +%s.%N; }
diff() { awk -v a="$1" -v b="$2" 'BEGIN{printf "%s", a-b}'; }

go build -o "$OUT/golife" ./cmd/golife

t0=$(now); go build -o "$OUT/stock" ./bench/reusebuf; t1=$(now)
"$OUT/golife" reuse -dir bench/reusebuf -out "$OUT/gen" . | tee "$OUT/reuse-report.txt"
t2=$(now); go build -overlay "$OUT/gen/overlay.json" -o "$OUT/generated" ./bench/reusebuf; t3=$(now)

{
  echo "{"
  printf '  "stock_build_sec": %s, "stock_bytes": %d,\n' "$(diff $t1 $t0)" "$(stat -c %s "$OUT/stock")"
  printf '  "generated_build_sec_excluding_golife_reuse": %s, "generated_bytes": %d,\n' "$(diff $t3 $t2)" "$(stat -c %s "$OUT/generated")"
  printf '  "golife_reuse_sec": %s\n' "$(diff $t2 $t1)"
  echo "}"
} | tee "$OUT/build.json"

ARGS="-n=${N:-20000} -rounds=${ROUNDS:-20} -seed=${SEED:-1}"
go run ./bench/pair -pairs "$PAIRS" -seed "${SEED:-1}" -out "$OUT/raw.json" \
  -config "stock=$OUT/stock -mode=stock $ARGS" \
  -config "generated=$OUT/generated -mode=stock $ARGS" \
  -config "hand-reuse=$OUT/stock -mode=hand-reuse $ARGS" | tee "$OUT/summary.md"
echo "raw measurements: $OUT/raw.json" >&2
