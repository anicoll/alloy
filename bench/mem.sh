#!/usr/bin/env bash
# Peak resident memory of the benchmarks in the Memory table of
# docs/PERFORMANCE.md, in MB. Same builds as run.sh (alloyc -O3,
# clang/clang++ -O3 -march=native, go build); each binary is run three
# times and the median peak is reported, so one stray run cannot move the
# number. Peak is read from /usr/bin/time -l on macOS and from GNU
# time -v on Linux. A benchmark without a Go version shows "-".
#
#   ./mem.sh [benchmark...]
set -u
here=$(cd "$(dirname "$0")" && pwd)
if [ $# -eq 0 ]; then
    set -- binarytrees csvagg editdist jsonparse logagg lru sieve wordmap
fi
out=$(mktemp -d)
trap 'rm -rf "$out"' EXIT

(cd "$here/.." && go build -o "$out/alloyc" ./cmd/alloyc) || exit 1

case $(uname -s) in
Darwin) timecmd=/usr/bin/time ;;
Linux)  timecmd=/usr/bin/time ;;
*)      echo "mem.sh: no peak-memory mode known for $(uname -s)" >&2; exit 1 ;;
esac
[ -x "$timecmd" ] || { echo "mem.sh: $timecmd not found" >&2; exit 1; }

# peak <binary> <stdout-file>: median peak resident set size in MB, or "fail".
# The last run's output is left in <stdout-file> for the agreement check.
peak() {
    local bin=$1 file=$2 i bytes="" line
    for ((i = 0; i < 3; i++)); do
        if [ "$(uname -s)" = Darwin ]; then
            (cd "$out" && "$timecmd" -l "$bin" >"$file" 2>"$out/timing") \
                || { echo fail; return; }
            # macOS prints the number first: "1064960  maximum resident set size"
            bytes="${bytes} $(awk '/^ *[0-9]+ +maximum resident set size$/{print $1}' "$out/timing")"
        else
            (cd "$out" && "$timecmd" -v "$bin" >"$file" 2>"$out/timing") \
                || { echo fail; return; }
            line=$(grep '^Maximum resident set size' "$out/timing")
            bytes="${bytes} $(( ${line##* } * 1024 ))"
        fi
    done
    # median of three, in bytes
    local mid
    mid=$(printf '%s\n' $bytes | sort -n | sed -n '2p')
    printf '%.1f\n' "$(awk -v b="$mid" 'BEGIN { printf "%.1f", b / 1048576 }')"
}

printf '%-14s %9s %9s %9s  %s\n' benchmark alloy c go MB
status=0
for name in "$@"; do
    a=build c=build g=build
    if "$out/alloyc" build -O3 -o "$out/$name.a" "$here/alloy/$name.alloy"; then
        a=$(peak "$out/$name.a" "$out/$name.a.out")
    fi
    cc="clang -O3 -march=native" src=$here/c/$name.c
    if [ ! -f "$src" ]; then cc="clang++ -std=c++20 -O3 -march=native" src=$here/c/$name.cc; fi
    libs="-lm -lpthread"
    grep -q '<zlib.h>' "$src" && libs="$libs -lz"
    if $cc -o "$out/$name.c" "$src" $libs; then
        c=$(peak "$out/$name.c" "$out/$name.c.out")
    fi
    if [ ! -d "$here/go/$name" ]; then
        g=-
    elif (cd "$here/.." && go build -o "$out/$name.g" "./bench/go/$name"); then
        g=$(peak "$out/$name.g" "$out/$name.g.out")
    fi
    verdict=ok
    [ "$g" = - ] || cmp -s "$out/$name.c.out" "$out/$name.g.out" || verdict="C and Go differ"
    cmp -s "$out/$name.a.out" "$out/$name.c.out" || verdict="ALLOY DIFFERS"
    [ "$verdict" = ok ] || status=1
    printf '%-14s %9s %9s %9s  %s\n' "$name" "$a" "$c" "$g" "$verdict"
done
exit $status
