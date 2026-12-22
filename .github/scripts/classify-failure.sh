#!/usr/bin/env bash
# Print "correctness" or "infrastructure" for a failed scheduled job.
# Correctness: a rewritten program behaved differently or did not compile, a
# release point was unsafe, or a stress test's assertion failed. Anything
# else, a missing log or a timeout included, is infrastructure: the run showed
# nothing either way.
#
# usage: classify-failure.sh difftest|stress FILE...
# A .jsonl file holds per-program results, written as each program ends, so a
# divergence counts even when the test log was cut off. Any other file is
# `go test -v` output.
set -euo pipefail
job=$1
shift
# The rewritten source is at fault only if the compiler said so: a build that
# timed out or was killed gives no source position and no exit status.
uncompilable='the rewritten source does not compile: / go [a-z -]+: exit status|rewritten build: [^"]*\.go:[0-9]+'
rows='"(diverged|unsafe)": ?true|"outcome": ?"discrepancy"|"err": ?"[^"]*('$uncompilable')'
case $job in
difftest) pattern='DIVERGENCE |UNSAFE DECISION |CONSERVATIVENESS FAILURE |became unsafe|(^|[^0-9])[1-9][0-9]* (divergences|unsafe analyser decisions)|'$uncompilable ;;
stress) pattern='^ *--- FAIL: ' ;;
*) echo "unknown job $job" >&2; exit 2 ;;
esac
for f in "$@"; do
  [ -f "$f" ] || continue
  case $f in
  *.jsonl) grep -qE "$rows" "$f" || continue ;;
  *)
    grep -qE "$pattern" "$f" || continue
    if [ "$job" = stress ] && grep -q 'panic: test timed out' "$f"; then continue; fi
    ;;
  esac
  echo correctness
  exit
done
echo infrastructure
