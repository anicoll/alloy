#!/bin/sh
# Reproduce the issue #133 public-diagnostics comparison.
#
# Uses only the stock toolchain and this repository's golife:
#   - external SSA analysis        (golife analyse)
#   - stock compiler escape/inline diagnostics fused by coverage
#     (go build -gcflags=-m via `golife coverage -escape=auto`)
# No forked toolchain is built (see decision.md). Fixtures are the
# development-only packages under testdata/compiler_native133; the
# frozen #119 holdout corpus is never touched.
#
# Usage: docs/research/compiler-native-133/reproduce.sh [workdir]
# Env:   GOLIFE_BIN to reuse an existing golife binary.
set -eu

HERE=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
ROOT=$(CDPATH= cd -- "$HERE/../../.." && pwd)
WORK=${1:-$(mktemp -d /tmp/compiler133.XXXXXX)}
mkdir -p "$WORK" "$HERE/results"
FIXTURES="closures append interfaces generics goroutines"

if [ -n "${GOLIFE_BIN:-}" ]; then
  GOLIFE=$GOLIFE_BIN
else
  GOLIFE="$WORK/golife"
  (cd "$ROOT" && go build -o "$GOLIFE" ./cmd/golife)
fi

cd "$ROOT/testdata/compiler_native133"
for fx in $FIXTURES; do
  go run "./$fx" > "$HERE/results/$fx.run.txt"
  "$GOLIFE" analyse -format=json "./$fx" > "$HERE/results/$fx.analyse.json"
  "$GOLIFE" coverage -escape=auto -format=json "./$fx" > "$HERE/results/$fx.coverage.json"
  echo "done $fx: $(cat "$HERE/results/$fx.run.txt")"
done

"$GOLIFE" appends ./append > "$HERE/results/append.appends.txt"

python3 "$HERE/summarise.py"
