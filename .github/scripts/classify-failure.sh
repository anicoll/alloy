#!/usr/bin/env bash
# Print "correctness" or "infrastructure" for a failed scheduled job's log.
# Correctness: a rewritten program behaved differently, a release point was
# unsafe, or a stress test's assertion failed. Anything else, a missing log or
# a timeout included, is infrastructure: the run showed nothing either way.
#
# usage: classify-failure.sh difftest|stress LOG [JSONL...]
# The .jsonl files are the per-program results, written as each program ends,
# so a divergence counts even when the test log was cut off.
set -euo pipefail
job=$1 log=$2
shift 2
for f in "$@"; do
  if [ -f "$f" ] && grep -qE '"(diverged|unsafe)": ?true|"outcome": ?"discrepancy"' "$f"; then echo correctness; exit; fi
done
case $job in
difftest) pattern='DIVERGENCE |UNSAFE DECISION |(^|[^0-9])[1-9][0-9]* (divergences|unsafe analyser decisions)' ;;
stress) pattern='^ *--- FAIL: ' ;;
*) echo "unknown job $job" >&2; exit 2 ;;
esac
if [ -f "$log" ] && grep -qE "$pattern" "$log" && ! { [ "$job" = stress ] && grep -q 'panic: test timed out' "$log"; }; then
  echo correctness
else
  echo infrastructure
fi
