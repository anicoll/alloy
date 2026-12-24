#!/usr/bin/env bash
# Builds and runs the benchmarks in Alloy, C and Go, checks that the outputs
# agree and prints the best wall time of N runs.
#
#   ./run.sh [-n N] [benchmark...]
set -u
here=$(cd "$(dirname "$0")" && pwd)
runs=3
if [ "${1:-}" = "-n" ]; then
    runs=$2
    shift 2
fi
if [ $# -eq 0 ]; then
    set -- $(cd "$here/alloy" && ls *.alloy | sed 's/\.alloy$//')
fi
out=$(mktemp -d)
trap 'rm -rf "$out"' EXIT

(cd "$here/.." && go build -o "$out/alloyc" ./cmd/alloyc) || exit 1

# best <binary> <stdout-file>: best wall time in seconds, or "fail".
best() {
    local bin=$1 file=$2 min="" i start end t
    for ((i = 0; i < runs; i++)); do
        start=$(date +%s%N)
        timeout 120 "$bin" >"$file" || { echo fail; return; }
        end=$(date +%s%N)
        t=$(((end - start) / 1000000))
        if [ -z "$min" ] || [ "$t" -lt "$min" ]; then min=$t; fi
    done
    printf '%d.%03d\n' $((min / 1000)) $((min % 1000))
}

printf '%-14s %9s %9s %9s  %s\n' benchmark alloy c go output
status=0
for name in "$@"; do
    a=build c=build g=build
    if "$out/alloyc" build -O3 -o "$out/$name.a" "$here/alloy/$name.alloy"; then
        a=$(best "$out/$name.a" "$out/$name.a.out")
    fi
    if clang -O3 -march=native -o "$out/$name.c" "$here/c/$name.c" -lm -lpthread; then
        c=$(best "$out/$name.c" "$out/$name.c.out")
    fi
    if (cd "$here/.." && go build -o "$out/$name.g" "./bench/go/$name"); then
        g=$(best "$out/$name.g" "$out/$name.g.out")
    fi
    verdict=ok
    cmp -s "$out/$name.c.out" "$out/$name.g.out" || verdict="C and Go differ"
    cmp -s "$out/$name.a.out" "$out/$name.c.out" || verdict="ALLOY DIFFERS"
    [ "$verdict" = ok ] || status=1
    printf '%-14s %9s %9s %9s  %s\n' "$name" "$a" "$c" "$g" "$verdict"
done
exit $status
