#!/usr/bin/env bash
# Reproduce the section 10 mutation study (issue #92). Run from the repository root of the audit worktree.
#   docs/audit/scripts/mutation.sh [outdir] [extra mutate.py args, e.g. --only M01,M10]
# It creates a throwaway detached worktree of the pinned revision, applies each mutant there (never in this
# tree, never committed), and removes the worktree afterwards.
set -euo pipefail
AUDIT=$(pwd)
OUT=$(realpath -m "${1:-mutation-out}"); shift || true
PIN=8025452171bfa6b3796b8d2863ad3d8c2b9d7dfc
SCRATCH=$(realpath -m "$AUDIT/../_scratch-mut")
mkdir -p "$OUT"
git worktree add --detach "$SCRATCH" "$PIN"
trap 'git worktree remove --force "$SCRATCH"' EXIT

# baseline binary + difftest corpus (generated programs and their stock output) + baseline replay
go build -o "$OUT/golife-baseline" ./cmd/golife
go test -c -o "$OUT/difftest.test" ./internal/audit/difftest
CORPUS="$OUT/corpus"
export GOLIFE_BIN="$OUT/golife-baseline"
ALLOY_DIFFTEST_BUILD_CORPUS="$CORPUS" ALLOY_DIFFTEST_N=40 ALLOY_DIFFTEST_SEED=9001 \
  ALLOY_DIFFTEST_PROFILES=simple,ambiguous,concurrent,quiet-simple,quiet-ambiguous,quiet-concurrent \
  "$OUT/difftest.test" -test.run TestBuildCorpus -test.count=1
ALLOY_DIFFTEST_CORPUS="$CORPUS" ALLOY_DIFFTEST_REPLAY_OUT="$OUT/baseline.jsonl" \
  "$OUT/difftest.test" -test.run TestReplayCorpus -test.count=1 -test.v

python3 docs/audit/scripts/mutate.py --audit-tree "$AUDIT" --scratch "$SCRATCH" --corpus "$CORPUS" \
  --baseline "$OUT/baseline.jsonl" --baseline-bin "$OUT/golife-baseline" --out "$OUT/results" "$@"
