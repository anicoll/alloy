#!/usr/bin/env bash
# Run the flag-profile difftest over a seed range in resumable chunks.
#
# usage: campaign.sh OUTDIR FIRST_SEED SEEDS [CHUNK]
#   PROFILES=bytes,typed   subset of the families, run as one campaign in OUTDIR
#   PAR=4                  programs in parallel
# Run from a clean checkout of the revision under test: the golife binary and
# the harness are both built from it. Run it on an idle machine: a rewritten
# program that takes longer than 10 s counts as a divergence, and no run repeats
# it.
#
# Without PROFILES it runs two campaigns, one after the other, each with an exit
# status, summary and retries of its own:
#   OUTDIR/enabled   the nine families of the enabled strategies
#   OUTDIR/slots     slots and combinedslots, which test a strategy that is off
#                    by default
# So a divergence in the second cannot fail the first, nor seal a chunk of it
# that holds harness errors. Both must cover the same revision, toolchain and
# range. The exit status is non-zero if either fails.
#
# What follows is about one campaign. OUTDIR belongs to it, and OUTDIR/config
# holds its revision, toolchain, range, chunk size and families. A rerun with any
# other is refused. One campaign at a time may use it (OUTDIR/lock). A chunk
# becomes OUTDIR/<seed>.jsonl only when it holds every program (seeds x families)
# and the test's exit status is explained by its rows; OUTDIR/<seed>.status seals
# both. So a rerun of the same command repeats an interrupted chunk and skips a
# finished one.
#
# A chunk with harness errors and no divergence is not sealed, because the
# errors may come from the machine, not the program. The run goes on with the
# next chunk and fails at the end. The chunk's files stay as
# OUTDIR/<seed>.errors-<n>.jsonl, .log and .status, and the next run of the same
# command retries the chunk. The summary lists every such attempt with its
# errors, also after a retry succeeded. An error that recurs fails each run. A
# chunk with a divergence is always sealed as it is, with its errors, and no run
# repeats it. If a chunk was interrupted, or the harness crashed, after it logged
# a divergence or an error, its log and rows stay as
# OUTDIR/<seed>.unfinished-<n>.log and .partial. The divergence fails the
# campaign whatever the repetition shows. The summary lists the error.
#
# summarise_flags.py then checks all the rows, not only the chunks this run
# added, and writes OUTDIR/summary.md. The exit status is non-zero for a
# missing program, an error, a divergence, or a family whose own strategy
# rewrote nothing over the whole range. Minimised divergences go to
# OUTDIR/fixtures. If PROFILES mixes the two kinds of family, slots and
# combinedslots have a section of their own in the summary.
set -euo pipefail
die() { echo "campaign: $*" >&2; exit 1; }
number='^[1-9][0-9]{0,8}$'
[[ ${2:-} =~ $number && ${3:-} =~ $number && ${4:-50} =~ $number ]] || die "usage: campaign.sh OUTDIR FIRST_SEED SEEDS [CHUNK]"
FIRST=$2 SEEDS=$3 CHUNK=${4:-50}
ENABLED=bytes,typed,typedslices,growth,regions,generics,methodvalues,reflection,combined
# These test -slots, which golife switches off by default. The harness permits it
# for those runs alone, and the summary reports them apart.
SLOTS=slots,combinedslots
KNOWN=$ENABLED,$SLOTS

if [ -z "${PROFILES:-}" ]; then
  [ ! -e "$1/config" ] || die "$1 holds a campaign of its own; name its families with PROFILES"
  part='' failed=''
  # A signal to this script must reach the campaign it is waiting for.
  for s in HUP:129 INT:130 TERM:143; do
    trap "kill -TERM \$part 2> /dev/null; wait \$part; exit ${s#*:}" "${s%:*}"
  done
  for p in enabled slots; do
    echo "== $p"
    families=$ENABLED
    [ "$p" = enabled ] || families=$SLOTS
    PROFILES=$families LIKE=$1/enabled/config "$BASH" "$0" "$1/$p" "${@:2}" &
    part=$!
    wait "$part" || failed+=" $p"
  done
  [ -z "$failed" ] || die "failed:$failed"
  exit 0
fi

FAMILIES=$PROFILES
FAMILIES=${FAMILIES// /}
# Checked before OUTDIR/config is written: a config with a mistyped family
# would refuse the corrected command.
seen=,
while read -r -d, f; do
  [[ -n $f && ,$KNOWN, == *",$f,"* ]] || die "PROFILES names an unknown family '$f'; known: $KNOWN"
  [[ $seen != *",$f,"* ]] || die "PROFILES names $f twice"
  seen+=$f,
done <<< "$FAMILIES,"
HERE=$(cd "$(dirname "$0")" && pwd)
OUT=$(mkdir -p "$1" && cd "$1" && pwd)
# An inherited setting must not choose another golife, corpus or repetition.
for v in $(compgen -e); do
  case $v in GOLIFE_BIN | ALLOY_*) unset "$v" ;; esac
done

# Every process of the harness inherits this descriptor. If this script is
# killed outright, the lock lasts until the harness has ended too.
exec 9> "$OUT/lock"
flock -n 9 || die "$OUT is in use by another campaign, or by a harness one left running"

[ -z "$(git status --porcelain)" ] || die "the checkout is not clean"
config="revision $(git rev-parse HEAD)
toolchain $(go version) GOFLAGS=$(go env GOFLAGS) GOEXPERIMENT=$(go env GOEXPERIMENT)
first $FIRST
seeds $SEEDS
chunk $CHUNK
families $FAMILIES"
if [ -n "${LIKE:-}" ] && [ -e "$LIKE" ]; then
  diff <(grep -v ^families "$LIKE") <(grep -v ^families <<< "$config") >&2 || die "$OUT would not cover what $LIKE does (< that, > this one)"
fi
if [ -e "$OUT/config" ]; then
  diff "$OUT/config" - <<< "$config" >&2 || die "$OUT belongs to a campaign with another configuration (< its, > this one)"
elif compgen -G "$OUT/*.jsonl" > /dev/null; then
  die "$OUT holds results but no config, so what they cover is unknown"
else
  echo "$config" > "$OUT/config"
fi

# free NAME prints the first NAME-<n> that no .jsonl or .log uses.
free() {
  local n=1
  while [ -e "$1-$n.jsonl" ] || [ -e "$1-$n.log" ]; do n=$((n + 1)); done
  echo "$1-$n"
}

child='' tmp=$(mktemp -d)
# The harness runs in a session of its own. It gives each program it starts a
# process group, so only the session reaches them all.
stop() {
  [ -n "$child" ] || return 0
  kill -KILL -- "$child" "-$child" 2> /dev/null || true
  wait "$child" 2> /dev/null || true
  for _ in {1..20}; do
    pkill -KILL -s "$child" || break
    sleep 0.1
  done
  child=''
}
trap 'stop; rm -rf "${tmp:?}"' EXIT
trap 'exit 129' HUP
trap 'exit 130' INT
trap 'exit 143' TERM

go build -o "$OUT/golife" ./cmd/golife 9>&-
go test -c -o "$OUT/difftest.test" ./internal/audit/difftest 9>&-
cd internal/audit/difftest
for ((s = FIRST; s < FIRST + SEEDS; s += CHUNK)); do
  [ -e "$OUT/$s.jsonl" ] && continue
  n=$((FIRST + SEEDS - s < CHUNK ? FIRST + SEEDS - s : CHUNK))
  # A divergence is logged at once, an error only as a row until the test ends.
  if grep -qs 'DIVERGENCE ' "$OUT/$s.log" || grep -qs '"outcome":"error"' "$OUT/$s.partial"; then
    name=$(free "$OUT/$s.unfinished")
    mv "$OUT/$s.log" "$name.log"
    [ ! -e "$OUT/$s.partial" ] || mv "$OUT/$s.partial" "$name.partial"
  fi
  rm -f "${OUT:?}/${s:?}.partial" "${OUT:?}/${s:?}.status"
  # FLAG_CHUNK: the positive control belongs to the range, see the summary.
  TMPDIR=$tmp GOLIFE_BIN="$OUT/golife" ALLOY_DIFFTEST_SEED=$s ALLOY_DIFFTEST_FLAG_N=$n ALLOY_DIFFTEST_FLAG_CHUNK=1 \
    ALLOY_DIFFTEST_FLAG_PROFILES="$FAMILIES" ALLOY_DIFFTEST_PAR="${PAR:-4}" ALLOY_DIFFTEST_STRICT=1 \
    ALLOY_DIFFTEST_FLAG_OUT="$OUT/$s.partial" ALLOY_DIFFTEST_FLAG_FIXTURES="$OUT/fixtures" \
    setsid "$OUT/difftest.test" -test.timeout 6h -test.run '^TestFlagProfiles$' -test.v > "$OUT/$s.log" 2>&1 &
  child=$!
  status=0
  wait "$child" || status=$?
  stop
  touch "$OUT/$s.partial"
  verdict=0
  python3 "$HERE/summarise_flags.py" --first "$s" --seeds "$n" --families "$FAMILIES" --exit-status "$status" "$OUT/$s.partial" || verdict=$?
  name=$OUT/$s said="done, test exit status $status"
  case $verdict in
    0) ;;
    3)
      name=$(free "$OUT/$s.errors")
      cp "$OUT/$s.log" "$name.log"
      said="not done: harness errors, see $name.log; the next run retries them"
      ;;
    *) die "seeds $s to $((s + n - 1)) show nothing; see $OUT/$s.log" ;;
  esac
  echo "$status $(sha256sum < "$OUT/$s.partial" | cut -d' ' -f1)" > "$name.status"
  mv "$OUT/$s.partial" "$name.jsonl"
  echo "seeds $s to $((s + n - 1)) $said"
done
python3 "$HERE/summarise_flags.py" --first "$FIRST" --seeds "$SEEDS" --families "$FAMILIES" "$OUT" > "$OUT/summary.md" ||
  die "failed; see $OUT/summary.md"
aside=$({ compgen -G "$OUT/*.errors-*.jsonl"; compgen -G "$OUT/*.unfinished-*.partial"; } | wc -l) || true
echo "passed with $aside attempts set aside for harness errors; see $OUT/summary.md"
