#!/usr/bin/env bash
# Reproduce the section 9 campaign (issue #92). Run from the repository root.
#   docs/audit/scripts/difftest.sh [outdir]
# Seeds, counts and results are written to outdir (default: ./difftest-out).
# Budget knobs (defaults reproduce the audit numbers; the default `go test ./...`
# runs a few seconds' worth only):
set -euo pipefail
OUT=${1:-difftest-out}; mkdir -p "$OUT"
export ALLOY_DIFFTEST_PAR=${ALLOY_DIFFTEST_PAR:-3}
BIN=$(mktemp -d)/golife
go build -o "$BIN" ./cmd/golife
export GOLIFE_BIN=$BIN
go test -c -o "$OUT/difftest.test" ./internal/audit/difftest
T="$OUT/difftest.test -test.v -test.timeout "${DIFFTEST_TIMEOUT:-2h}" -test.count=1"

# 9.2 differential execution against the poisoning oracle: analyser decisions.
# 250 seeds x {simple, ambiguous, concurrent} (seed 1..250), and 100 seeds x quiet-* profiles.
ALLOY_DIFFTEST_PROFILES=simple,ambiguous,concurrent ALLOY_DIFFTEST_N=${N_PLAIN:-250} ALLOY_DIFFTEST_REPS=2 \
  ALLOY_DIFFTEST_OUT="$OUT/analyser.jsonl" $T -test.run TestGeneratedSmoke | tee "$OUT/analyser.log"
ALLOY_DIFFTEST_PROFILES=quiet-simple,quiet-ambiguous,quiet-concurrent ALLOY_DIFFTEST_N=${N_QUIET:-100} ALLOY_DIFFTEST_REPS=2 \
  ALLOY_DIFFTEST_OUT="$OUT/quiet.jsonl" $T -test.run TestGeneratedSmoke | tee "$OUT/quiet.log"

# 9.2 differential execution of the real transformer: stock vs `golife reuse` overlay.
ALLOY_DIFFTEST_SEED=1 ALLOY_DIFFTEST_LOOP_N=${N_LOOP:-120} ALLOY_DIFFTEST_LOOP_OUT="$OUT/reuse.jsonl" $T -test.run TestLoopReuseSmoke | tee "$OUT/reuse.log"

# 9.3 metamorphic variants.
ALLOY_DIFFTEST_META_N=${N_META:-150} $T -test.run TestMetamorphic | tee "$OUT/metamorphic.log"

# 9.4 minimise one counterexample into a fixture, e.g.:
#   ALLOY_DIFFTEST_MIN=simple:19 ALLOY_DIFFTEST_FIXTURE_DIR=docs/audit/testdata ALLOY_DIFFTEST_FIXTURE_ID=DIFF-xxx \
#     $T -test.run TestMinimiseSeed
