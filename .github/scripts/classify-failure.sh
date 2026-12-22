#!/usr/bin/env bash
# Print "correctness" or "infrastructure" for a failed scheduled job's log.
# Correctness: a rewritten program behaved differently, a release point was
# unsafe, or a stress test's assertion failed. Anything else, a missing log or
# a timeout included, is infrastructure: the run showed nothing either way.
#
# usage: classify-failure.sh difftest|stress LOG
set -euo pipefail
case $1 in
difftest) pattern='DIVERGENCE |UNSAFE DECISION |(^|[^0-9])[1-9][0-9]* (divergences|unsafe analyser decisions)' ;;
stress) pattern='^ *--- FAIL: ' ;;
*) echo "unknown job $1" >&2; exit 2 ;;
esac
if [ -f "$2" ] && grep -qE "$pattern" "$2" && ! { [ "$1" = stress ] && grep -q 'panic: test timed out' "$2"; }; then
  echo correctness
else
  echo infrastructure
fi
