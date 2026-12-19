#!/usr/bin/env bash
# Issue #76 evaluation: slotcache workloads, stock vs tuned vs manual vs
# generated per-slot reuse, at several operation counts, alternating
# variants within each repetition. Usage: bench/eval-slots.sh [outfile]
set -euo pipefail
OUT="${1:-bench/results/slots/slotcache-raw.txt}"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"
BIN="$(mktemp -d)"
mkdir -p "$(dirname "$OUT")"
go build -o "$BIN/golife" ./cmd/golife
go build -o "$BIN/stock" ./bench/slotcache
"$BIN/golife" reuse -slots -dir bench/slotcache -out "$BIN/gen" . > "$BIN/reuse.txt"
go build -overlay "$BIN/gen/overlay.json" -o "$BIN/alloy" ./bench/slotcache
"$BIN/golife" reuse -slots -max-retain=4096 -dir bench/slotcache -out "$BIN/gen4k" . > /dev/null
go build -overlay "$BIN/gen4k/overlay.json" -o "$BIN/alloy4k" ./bench/slotcache
cp "$BIN/reuse.txt" "$(dirname "$OUT")/reuse-report.txt"
: > "$OUT"
REPS="${REPS:-3}"
for W in uniform skewed hot variable oversized readheavy; do
  for N in 20000 200000 2000000; do
    for R in $(seq 1 "$REPS"); do
      echo "$("$BIN/stock" -workload=$W -n=$N | sed 's/^/stock /')" >> "$OUT"
      echo "$(GOGC=400 "$BIN/stock" -workload=$W -n=$N | sed 's/^/tuned /')" >> "$OUT"
      echo "$("$BIN/stock" -workload=$W -n=$N -mode=hand | sed 's/^/hand /')" >> "$OUT"
      echo "$("$BIN/alloy" -workload=$W -n=$N | sed 's/^/alloy /')" >> "$OUT"
      if [ "$W" = oversized ]; then echo "$("$BIN/alloy4k" -workload=$W -n=$N | sed 's/^/alloy4k /')" >> "$OUT"; fi
    done
  done
done
for N in 200000 2000000; do
  for R in $(seq 1 "$REPS"); do
    echo "$("$BIN/stock" -workload=mapcache -n=$N | sed 's/^/stock /')" >> "$OUT"
    echo "$("$BIN/stock" -workload=mapcache -n=$N -mode=hand | sed 's/^/hand /')" >> "$OUT"
    echo "$("$BIN/alloy" -workload=mapcache -n=$N | sed 's/^/alloy /')" >> "$OUT"
  done
done
for W in retained lockedget worker; do
  for R in $(seq 1 "$REPS"); do
    echo "$("$BIN/stock" -workload=$W -n=200000 | sed 's/^/stock /')" >> "$OUT"
    echo "$("$BIN/alloy" -workload=$W -n=200000 | sed 's/^/alloy /')" >> "$OUT"
  done
done
echo "wrote $OUT"
