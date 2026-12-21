#!/bin/sh
# Usage: run.sh <golife-binary> [case/kind ...]. Prints one line per fixture:
# the exact command is `golife run -shadow=native [-plan=$PLAN] -format=json .` run in the fixture directory (default plan = analyser; set PLAN=scope or PLAN=reclaim to override).
G=$1; shift
cd "$(dirname "$0")" || exit 2
[ $# -eq 0 ] && set -- $((ls -d */*/ ; ls -d p?_*/) | sed 's,/$,,' | grep -v '^helper')
for d in "$@"; do
  out=$(cd "$d" && GOMAXPROCS=4 "$G" run -shadow=native ${PLAN:+-plan=$PLAN} -format=json . 2>/dev/null)
  printf '%s\tcomplete=%s violations=%s gaps=%s\n' "$d" \
    "$(echo "$out" | grep '"complete"' | sed "s/.*: //; s/,//")" \
    "$(echo "$out" | grep '^  "violations"' | tr -dc 0-9)" \
    "$(echo "$out" | grep '^  "coverage_gaps"' | tr -dc 0-9)"
done
