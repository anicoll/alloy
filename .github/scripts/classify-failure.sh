#!/usr/bin/env bash
# Print "correctness", "slots" or "infrastructure" for a failed scheduled job.
# Correctness: a rewritten program behaved differently or did not compile, a
# release point was unsafe, or an assertion of the stress or challenge tests failed. Slots: the
# same, but only in the families of slot reuse, which golife switches off by
# default. Anything else, a missing log or a timeout included, is
# infrastructure: the run showed nothing either way.
#
# usage: classify-failure.sh difftest|stress|challenge FILE...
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
# The lines and rows that are about one program of the slot families, and the
# total that the test prints over all families after a line for each program.
slots='(DIVERGENCE|ERROR) (slots|combinedslots) seed=|DIVERGENCE (without a seed: "(slots|combinedslots): |on a harmless statement )'
slotrows='"profile": ?"(slots|combinedslots)"'
total='divergences: in [0-9]+ a transformation changed program output'
case $job in
difftest) pattern='DIVERGENCE |UNSAFE DECISION |CONSERVATIVENESS FAILURE |became unsafe|(^|[^0-9])[1-9][0-9]* (divergences|unsafe analyser decisions)|'$uncompilable ;;
stress | challenge) pattern='^ *--- FAIL: ' ;;
*) echo "unknown job $job" >&2; exit 2 ;;
esac
kind=infrastructure
for f in "$@"; do
  [ -f "$f" ] || continue
  case $f in
  *.jsonl) wrong=$(grep -E "$rows" "$f") || continue; off=$slotrows ;;
  *)
    wrong=$(grep -E "$pattern" "$f") || continue
    # A run that was cut short fails tests that prove nothing. The challenge
    # tests still name what they found: a finding that is not on record is NEW.
    # A check that was not finished is NEW too, but it is no finding.
    # No grep -q behind the pipe: it would stop early, and with pipefail the
    # first grep's broken pipe would hide the finding in a long log.
    if [ "$job" != difftest ] && grep -qE 'panic: test timed out|the deadline of the whole run is over' "$f" &&
      [ -z "$(grep -E '\(NEW[,)]' "$f" | grep -v 'not finished before the deadline of the whole run')" ]; then continue; fi
    off="$slots|$total"
    ;;
  esac
  # Slots only if every such line is, and one names a program.
  if [ "$job" = difftest ] && grep -qE "$slots|$slotrows" <<< "$wrong" && ! grep -qvE "$off" <<< "$wrong"; then
    kind=slots
    continue
  fi
  echo correctness
  exit
done
echo "$kind"
