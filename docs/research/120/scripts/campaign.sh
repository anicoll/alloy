#!/usr/bin/env bash
# Run the flag-profile difftest over a seed range in resumable chunks.
#
# usage: campaign.sh OUTDIR FIRST_SEED SEEDS [CHUNK]
#   PROFILES=bytes,typed   subset of the families
#   PAR=4                  programs in parallel
# Run from a clean checkout of the revision under test: the golife binary and
# the harness are both built from it. Each chunk writes OUTDIR/<seed>.jsonl
# when complete, so a rerun of the same command skips finished chunks.
# Minimised divergences go to OUTDIR/fixtures. Then:
#   summarise_flags.py OUTDIR > summary.md
set -euo pipefail
OUT=$(mkdir -p "$1" && cd "$1" && pwd); FIRST=$2; SEEDS=$3; CHUNK=${4:-50}
REV=$(git rev-parse HEAD)
[ -z "$(git status --porcelain)" ] || { echo "the checkout is not clean" >&2; exit 1; }
if [ -e "$OUT/revision" ] && [ "$(cat "$OUT/revision")" != "$REV" ]; then
  echo "$OUT holds results for $(cat "$OUT/revision"), not $REV" >&2; exit 1
fi
echo "$REV" > "$OUT/revision"
go version > "$OUT/toolchain"
go build -o "$OUT/golife" ./cmd/golife
go test -c -o "$OUT/difftest.test" ./internal/audit/difftest
status=0
for ((s = FIRST; s < FIRST + SEEDS; s += CHUNK)); do
  [ -e "$OUT/$s.jsonl" ] && continue
  n=$((FIRST + SEEDS - s < CHUNK ? FIRST + SEEDS - s : CHUNK))
  (cd internal/audit/difftest && GOLIFE_BIN="$OUT/golife" ALLOY_DIFFTEST_SEED=$s ALLOY_DIFFTEST_FLAG_N=$n \
    ALLOY_DIFFTEST_FLAG_PROFILES="${PROFILES:-}" ALLOY_DIFFTEST_PAR="${PAR:-4}" ALLOY_DIFFTEST_STRICT=1 \
    ALLOY_DIFFTEST_FLAG_OUT="$OUT/$s.partial" ALLOY_DIFFTEST_FLAG_FIXTURES="$OUT/fixtures" \
    "$OUT/difftest.test" -test.timeout 6h -test.run '^TestFlagProfiles$' -test.v > "$OUT/$s.log" 2>&1) || status=1
  mv "$OUT/$s.partial" "$OUT/$s.jsonl"
  echo "seeds $s to $((s + n - 1)) done"
done
exit $status
