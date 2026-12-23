#!/usr/bin/env bash
# Issue #128: deterministic reclamation feasibility over four groups of
# programs. Analysis only.
#
# development    nine programs in bench/ that run their loop through
#                bench/internal/measure, which writes the exact profile, the
#                runtime totals and the collector figures.
# retrospective  holdout v1, jsonparse and mutablecache, unmodified. NOT
#                independent evidence: see bench/HOLDOUT.md. Their runners
#                write no profile, so their test binaries are profiled. One
#                run holds the stock mode once, the hand-reuse mode twice, the
#                fixture and the testing package.
# real           golife itself, analysing bench/cliparse, through the
#                benchmark BenchmarkSelfCoverage in cmd/golife.
# public         two programs that others wrote, unmodified. gofmt from the Go
#                toolchain formats package net/http, through its own test
#                TestAll. callgraph from golang.org/x/tools, in the version of
#                go.mod, analyses bench/cliparse with -algo=rta.
#
# The frozen holdout v2 (bench/holdout-v2, #119) may not be given to golife
# before Phase B and is not used.
#
# usage: docs/research/reclamation-128/reproduce.sh [outdir]
#   GOLIFE=path   use a built golife instead of building ./cmd/golife
#   SCOPES="application all"   analysis scopes
#   WORKLOADS="reusebuf ..."   subset of the workloads, from any group
# Run from the repository root. Per workload it writes
#   W.metrics.json   runtime totals of the profiled run
#   W.run.json       one ordinary run: GC cycles, GC CPU, scannable space, heap at end
#   W.origin.json    retrospective programs, in place of those two: the share of
#                    the profile under each of the program's own entry points
#   times.txt        seconds each analysis took, both formats side by side
#   SCOPE/W.{json,txt}   (json reduced by compact.py; KEEP_FULL=1 keeps the full
#                    report, up to about 30 MB each) golife coverage -reclamation (application: the
#                    workload's own package; all: every dependency, the
#                    standard library included)
#   top5/W.*         golife, gofmt and callgraph, in place of the scope "all":
#                    their own code and the five packages that allocate most in
#                    the profile. With every dependency the analysis of golife
#                    was stopped after 25 minutes and 5.9 GB.
# and summarise.py renders SCOPE/summary.md.
set -euo pipefail
OUT=${1:-docs/research/reclamation-128/results}
SCOPES=${SCOPES:-application all}
WORKLOADS=${WORKLOADS:-reusebuf httpreq compress pprofparse jsondecode slogbench tmplrender cliparse typedreuse jsonparse mutablecache golife gofmt callgraph}
BIN=$(mktemp -d)
trap 'rm -rf "$BIN"' EXIT
mkdir -p "$OUT"
: > "$OUT/times.txt"
if [ -z "${GOLIFE:-}" ]; then
  go build -o "$BIN/golife" ./cmd/golife
  GOLIFE="$BIN/golife"
fi
declare -A OPS=([reusebuf]=5000 [httpreq]=5000 [compress]=3000 [pprofparse]=1500 [jsondecode]=2000 [slogbench]=2000 [tmplrender]=2000 [cliparse]=2000 [typedreuse]=2000)
# How often the retrospective tests repeat, so that the start of the test
# binary does not outweigh the program.
TEST_COUNT=100

# test_profile PACKAGE FUNCTIONS FLAGS...: profile PACKAGE's test binary at
# rate 1 in its own directory, and record what allocated under FUNCTIONS, if any
# are named. golife's are not: it loads packages in goroutines of their own.
test_profile() {
  local pkg=$1 funcs=$2
  shift 2
  (cd "$pkg" && go test -c -o "$BIN/$W.test" .)
  (cd "$pkg" && "$BIN/$W.test" -test.memprofilerate=1 -test.memprofile="$BIN/$W.prof" "$@" >/dev/null)
  [ -n "$funcs" ] || return 0
  go tool pprof -unit=B -sample_index=alloc_space -top -cum -nodefraction=0 -nodecount=1000000 "$BIN/$W.prof" 2>/dev/null |
    python3 -c '
import json, re, sys
want, out = sys.argv[1].split(), {}
for line in sys.stdin:
    if m := re.search(r"of (\d+)B total", line):
        out["total"] = int(m[1])
    f = line.split()
    if len(f) >= 6 and f[5].rsplit(".", 1)[-1] in want and f[3].endswith("B"):
        out[f[5].rsplit(".", 1)[-1]] = int(f[3][:-1])
json.dump(out, sys.stdout)
print()' "$funcs" > "$OUT/$W.origin.json"
}

for W in $WORKLOADS; do
  TARGET=(-dir "bench/$W" .)
  case $W in
  jsonparse | mutablecache)
    test_profile "./bench/$W" "runStock runHandReuse buildInput" -test.count=$TEST_COUNT
    RUNTIME=()
    ;;
  golife)
    test_profile ./cmd/golife "" -test.run='^$' -test.bench='^BenchmarkSelfCoverage$' -test.benchtime=1x
    RUNTIME=()
    # Its own code is all of these packages, not only the command.
    TARGET=(-dir . ./cmd/golife ./internal/...)
    ;;
  gofmt)
    # One goroutine, so that the number of CPUs does not change the profile.
    test_profile "$(go env GOROOT)/src/cmd/gofmt" "" -test.run='^TestAll$' -n=1 \
      -files="$(ls "$(go env GOROOT)"/src/net/http/*.go | paste -sd,)"
    RUNTIME=()
    TARGET=(-dir "$(go env GOROOT)/src/cmd/gofmt" .)
    ;;
  callgraph)
    go build -o "$BIN/$W" golang.org/x/tools/cmd/callgraph
    GODEBUG=memprofilerate=1 "$BIN/$W" -algo=rta -format=digraph -memprofile="$BIN/$W.prof" ./bench/cliparse >/dev/null
    RUNTIME=()
    TARGET=(-dir . golang.org/x/tools/cmd/callgraph)
    ;;
  *)
    go build -o "$BIN/$W" "./bench/$W"
    "$BIN/$W" -mode=stock -ops="${OPS[$W]}" -seed=1 -memprofile="$BIN/$W.prof" -metrics-out="$OUT/$W.metrics.json" >/dev/null
    "$BIN/$W" -mode=stock -ops="${OPS[$W]}" -seed=1 > "$OUT/$W.run.json"
    RUNTIME=(-runtime-metrics="$OUT/$W.metrics.json")
    ;;
  esac
  for SC in $SCOPES; do
    SCOPE=(-scope="$SC")
    case $W/$SC in
    golife/all | gofmt/all | callgraph/all) SC=top5 SCOPE=(-scope=application -top-allocation-packages=5) ;;
    esac
    mkdir -p "$OUT/$SC"
    START=$SECONDS
    for F in text json; do
      EXT=json; [ $F = text ] && EXT=txt
      "$GOLIFE" coverage -reclamation "${SCOPE[@]}" -escape=auto -profile="$BIN/$W.prof" "${RUNTIME[@]}" -format=$F "${TARGET[@]}" > "$OUT/$SC/$W.full.$EXT" &
    done
    wait -n; wait -n
    echo "$W $SC $((SECONDS - START))s" >> "$OUT/times.txt"
    mv "$OUT/$SC/$W.full.txt" "$OUT/$SC/$W.txt"
    python3 docs/research/reclamation-128/compact.py < "$OUT/$SC/$W.full.json" > "$OUT/$SC/$W.json"
    [ -n "${KEEP_FULL:-}" ] || rm "$OUT/$SC/$W.full.json"
  done
  echo "$W done"
done
# Reports must not carry this machine's paths. In `all` scope that includes
# the standard library's, under GOROOT, and other modules', under GOMODCACHE.
# GOROOT goes first: a downloaded toolchain lives inside the module cache.
GOROOT_DIR=$(go env GOROOT)
MODCACHE_DIR=$(go env GOMODCACHE)
DIRS=
for SC in $SCOPES top5; do [ -d "$OUT/$SC" ] && DIRS="$DIRS $SC"; done
for SC in $DIRS; do
  sed -i -e "s#$BIN/##g" -e "s#$PWD/##g" -e "s#$GOROOT_DIR/##g" -e "s#$MODCACHE_DIR/##g" -e "s#$(cd "$OUT" && pwd)/##g" "$OUT/$SC"/*.txt "$OUT/$SC"/*.json
done
for SC in $DIRS; do
  python3 docs/research/reclamation-128/summarise.py "$OUT/$SC" > "$OUT/$SC/summary.md"
done
