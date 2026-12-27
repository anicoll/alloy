#!/usr/bin/env bash
# Compile time of one small program: alloyc build at -O0, -O1 and -O3 with
# the program cache off, best of N runs, then a second alloyc run with the
# cache on (the first run fills it). The --time breakdown of one -O3 build
# is printed at the end. Defaults to examples/pipeline.alloy: 86 lines,
# no arguments and no input, so a cached run can be timed as written.
#
#   ./compile.sh [-n runs] [program.alloy]
set -u
here=$(cd "$(dirname "$0")" && pwd)
runs=5
if [ "${1:-}" = "-n" ]; then
    runs=$2
    shift 2
fi
src=${1:-"$here/../examples/pipeline.alloy"}
[ -f "$src" ] || { echo "compile.sh: no such file: $src" >&2; exit 1; }
out=$(mktemp -d)
trap 'rm -rf "$out"' EXIT

(cd "$here/.." && go build -o "$out/alloyc" ./cmd/alloyc) || exit 1
printf 'program: %s (%s lines)\n' "$src" "$(wc -l < "$src" | tr -d ' ')"

# best <command...>: best wall time in seconds, or "fail".
best() {
    local i start end t min=""
    for ((i = 0; i < runs; i++)); do
        start=$(date +%s%N)
        "$@" >"$out/last.out" 2>"$out/last.err" || { echo fail; return; }
        end=$(date +%s%N)
        t=$(((end - start) / 1000000))
        if [ -z "$min" ] || [ "$t" -lt "$min" ]; then min=$t; fi
    done
    printf '%d.%03d\n' $((min / 1000)) $((min % 1000))
}

# Cold builds: without ALLOYC_CACHE=off the second build would be a cache hit.
export ALLOYC_CACHE=off
for opt in 0 1 3; do
    printf 'build -O%s: %s s\n' "$opt" \
        "$(best "$out/alloyc" build -O$opt -o "$out/app" "$src")"
done
unset ALLOYC_CACHE

# Cached run: the warm-up run fills the cache; the timed runs hit it.
"$out/alloyc" run "$src" >"$out/warm.out" 2>"$out/warm.err" || exit 1
printf 'run (cached): %s s\n' "$(best "$out/alloyc" run "$src")"

printf '%s\n' 'phase breakdown, one -O3 build (--time):'
ALLOYC_CACHE=off "$out/alloyc" build --time -O3 -o "$out/app" "$src" 2>&1 >/dev/null
