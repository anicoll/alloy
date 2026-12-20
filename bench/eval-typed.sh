#!/usr/bin/env bash
# Issue #78 evaluation: for each typed-reuse workload, paired order-randomised
# trials of stock, tuned GC (GOGC=400), manual typed reuse, and the stock
# source rewritten by `golife reuse -typed -trust-decoders`, plus the escape
# analysis verdict, binary size and build time.
# Usage: bench/eval-typed.sh [outdir]   (PAIRS=10 OPS=2000 to override)
set -euo pipefail
OUT="${1:-bench/results/typed}"
PAIRS="${PAIRS:-10}"
OPS="${OPS:-2000}"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"
BIN="$(mktemp -d)"
mkdir -p "$OUT"
go build -o "$BIN/golife" ./cmd/golife
now() { python3 -c 'import time; print(time.perf_counter())'; }
t0=$(now); go build -o "$BIN/stock" ./bench/typedreuse; t1=$(now)
"$BIN/golife" reuse -typed -trust-decoders -format=json -dir bench/typedreuse -out "$BIN/gen" . > "$OUT/reuse-report.json"
"$BIN/golife" reuse -typed -trust-decoders -dir bench/typedreuse . > "$OUT/reuse-report.txt" || true
"$BIN/golife" reuse -typed -typed-escape=false -trust-decoders -dir bench/typedreuse -out "$BIN/forced" . > /dev/null
t2=$(now); go build -overlay "$BIN/gen/overlay.json" -o "$BIN/alloy" ./bench/typedreuse; t3=$(now)
go build -overlay "$BIN/forced/overlay.json" -o "$BIN/forced-bin" ./bench/typedreuse
python3 - "$BIN" "$OUT" $t0 $t1 $t2 $t3 <<'PY'
import os, sys, json
b, out, t0, t1, t2, t3 = sys.argv[1], sys.argv[2], *map(float, sys.argv[3:])
json.dump({"stock_binary_bytes": os.path.getsize(b+"/stock"), "alloy_binary_bytes": os.path.getsize(b+"/alloy"),
           "stock_build_sec": round(t1-t0, 2), "alloy_build_sec": round(t3-t2, 2)}, open(out+"/build.json", "w"))
PY
# Retention: live heap after the work and a forced collection, at three
# operation counts. Reuse must keep this bounded and independent of the count.
: > "$OUT/retention.jsonl"
for W in recscalar recstrings recslices recptrs nested typedslice; do
  for N in 200 2000 20000; do
    for V in "stock:$BIN/stock -mode=stock" "hand:$BIN/stock -mode=hand" "alloy:$BIN/alloy -mode=stock"; do
      name="${V%%:*}"; cmd="${V#*:}"
      echo "$($cmd -workload=$W -ops=$N -retention | sed "s/^{/{\"variant\":\"$name\",/")" >> "$OUT/retention.jsonl"
    done
  done
done
for W in recscalar recstrings recslices recptrs nested typedslice stackrec; do
  D="$OUT/$W"; mkdir -p "$D"
  ARGS="-workload=$W -ops=$OPS -seed=1"
  CONFIGS=(-config "A-stock=$BIN/stock -mode=stock $ARGS" -config "B-tuned-gc=env GOGC=400 $BIN/stock -mode=stock $ARGS")
  if [ "$W" != stackrec ]; then
    CONFIGS+=(-config "C-hand=$BIN/stock -mode=hand $ARGS" -config "E-generated=$BIN/alloy -mode=stock $ARGS")
  else
    CONFIGS+=(-config "G-forced=$BIN/forced-bin -mode=stock $ARGS")
  fi
  go run ./bench/pair -pairs "$PAIRS" -seed 1 -out "$D/raw.json" "${CONFIGS[@]}" > "$D/summary.md"
done
echo "wrote $OUT"
