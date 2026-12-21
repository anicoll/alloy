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
#   E generated   the stock source rewritten by `golife reuse` with the
#                 analyser-plan engine (only when it rewrote at least one site;
#                 otherwise it equals A)
#   (The legacy transformer was removed in #118; the plan engine dominated
#   it on the corpus, so no F-legacy baseline remains.)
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
"$OUT/golife" coverage -transform $REUSE_FLAGS -escape=auto -pipeline -profile="$OUT/mem.prof" -runtime-metrics="$OUT/metrics.json" -dir "bench/$W" . > "$OUT/coverage.txt"
"$OUT/golife" coverage -transform $REUSE_FLAGS -escape=auto -pipeline -profile="$OUT/mem.prof" -runtime-metrics="$OUT/metrics.json" -format=json -dir "bench/$W" . > "$OUT/coverage.json"
# Native verification of the reclamation plans (evidence only; may be unavailable
# for packages the single-package native runner cannot build).
# golife's own -timeout (default 30s) bounds the instrumented run, so pass NATIVE_TIMEOUT through; the outer
# timeout is a backstop that also covers golife's 5 min tidy and 5 min build limits; -k kills a golife that ignores TERM.
# Exit 124 (timed out) is a hard failure: the verification is incomplete and the script must not carry on.
native_rc=0
timeout -k 10 "$(( ${NATIVE_TIMEOUT:-900} + 660 ))" "$OUT/golife" run -shadow=native -plan=reclaim -timeout="${NATIVE_TIMEOUT:-900}s" -format=json -program-args="${NATIVE_ARGS:--ops=20}" -dir "bench/$W" . > "$OUT/native-plans.json" 2> "$OUT/native-plans.err" || native_rc=$?
if [ "$native_rc" -eq 124 ] || [ "$native_rc" -eq 137 ]; then
  echo "native plan verification TIMED OUT (exit $native_rc); incomplete, aborting; see native-plans.err" >&2
  exit 1
elif [ "$native_rc" -ne 0 ]; then
  echo "native plan verification reported violations or failed (exit $native_rc); see native-plans.err" >&2
fi
# No report, or a timed-out/killed run, is a step failure. A report with complete:false (static coverage gaps) continues
# but is marked INCOMPLETE in coverage-native.txt so it never reads as verified. A nonzero native exit is marked FAILED
# there with the exit code and violation count, whatever the report says.
NATIVE_STATE=none
VIOLATIONS=unknown
if [ -s "$OUT/native-plans.json" ]; then
  NATIVE_STATE=$(python3 - "$OUT/native-plans.json" <<'PY'
import json, sys
try:
    r = json.load(open(sys.argv[1]))
except Exception:
    print("bad"); sys.exit(0)
n = r.get("violations", "unknown")
if r.get("report_missing"):
    print("missing", n)
elif r.get("complete"):
    print("complete", n)
else:
    print("incomplete", n, r.get("coverage_gaps", len(r.get("gaps") or [])))
PY
)
  read -r NATIVE_STATE VIOLATIONS GAPS <<<"$NATIVE_STATE $([ "$NATIVE_STATE" = bad ] && echo unknown)"
  case "$NATIVE_STATE" in
    missing|bad)
      echo "native plan verification produced no usable report ($NATIVE_STATE; timed out, killed or crashed); aborting; see native-plans.err" >&2
      exit 1;;
  esac
fi
: > "$OUT/coverage-native.txt"
if [ "$native_rc" -ne 0 ]; then
  echo "FAILED/INCOMPLETE: native run exit $native_rc, $VIOLATIONS violation(s) - not a verified result" | tee -a "$OUT/coverage-native.txt" >&2
fi
if [ "$NATIVE_STATE" = incomplete ] && { [ "$native_rc" -eq 0 ] || [ "$GAPS" -gt 0 ]; }; then
  echo "INCOMPLETE: $GAPS gaps - not a verified result" | tee -a "$OUT/coverage-native.txt" >&2
fi
if [ "$NATIVE_STATE" != none ]; then
  "$OUT/golife" coverage -transform $REUSE_FLAGS -escape=auto -native-plans="$OUT/native-plans.json" -profile="$OUT/mem.prof" -runtime-metrics="$OUT/metrics.json" -dir "bench/$W" . >> "$OUT/coverage-native.txt" || true
fi
# Analysis plus transformation wall time.
python3 - "$OUT" "bench/$W" "$REUSE_FLAGS" <<'PY'
import subprocess, sys, time, json
out, d, flags = sys.argv[1], sys.argv[2], sys.argv[3].split()
t = {}
for name, cmd in {"analysis_ms": [out+"/golife","analyse","-dir",d,"."], "reuse_plan_ms": [out+"/golife","reuse",*flags,"-dir",d,"-out",out+"/t1","."]}.items():
    best = None
    for _ in range(3):
        s = time.perf_counter(); subprocess.run(cmd, capture_output=True); e = (time.perf_counter()-s)*1000
        best = e if best is None else min(best, e)
    t[name] = round(best, 1)
json.dump(t, open(out+"/timing.json", "w"))
print("timing (min of 3, includes package load):", t, file=sys.stderr)
PY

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
