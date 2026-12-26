#!/usr/bin/env bash
# Builds and runs the benchmarks in Alloy, C and Go, checks that the outputs
# agree and prints the best wall time of N runs. X.cc instead of X.c is C++. A benchmark without a Go
# version shows "-". A version using the C++ standard library, X_std.cc, is shown on a line of
# its own, and so is a Rust version, rust/X.rs, if rustc is there.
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
        (cd "$out" && exec timeout 120 "$bin" >"$file") || { echo fail; return; }
        end=$(date +%s%N)
        t=$(((end - start) / 1000000))
        if [ -z "$min" ] || [ "$t" -lt "$min" ]; then min=$t; fi
    done
    printf '%d.%03d\n' $((min / 1000)) $((min % 1000))
}

printf '%-14s %9s %9s %9s  %s\n' benchmark alloy c go output
status=0
for name in "$@"; do
    a=build c=build g=build note=
    case $name in
    sortints) note="(C is qsort, which can't inline the comparison: see the C++ line)" ;;
    spawn | pingpong) note="(C uses OS threads, not tasks: not like for like, compare with Go)" ;;
    wordmap) note="(C: hand-written fixed-size table that borrows its keys)" ;;
    deflate | deflate1 | inflate) note="(C is the system's zlib)" ;;
    esac
    if "$out/alloyc" build -O3 -o "$out/$name.a" "$here/alloy/$name.alloy"; then
        a=$(best "$out/$name.a" "$out/$name.a.out")
    fi
    cc="clang -O3 -march=native" src=$here/c/$name.c
    if [ ! -f "$src" ]; then cc="clang++ -std=c++20 -O3 -march=native" src=$here/c/$name.cc note="$note (C++)"; fi
    libs="-lm -lpthread"
    grep -q '<zlib.h>' "$src" && libs="$libs -lz"
    if $cc -o "$out/$name.c" "$src" $libs; then
        c=$(best "$out/$name.c" "$out/$name.c.out")
    fi
    if [ ! -d "$here/go/$name" ]; then
        g=-
    elif (cd "$here/.." && go build -o "$out/$name.g" "./bench/go/$name"); then
        g=$(best "$out/$name.g" "$out/$name.g.out")
    fi
    verdict=ok
    [ "$g" = - ] || cmp -s "$out/$name.c.out" "$out/$name.g.out" || verdict="C and Go differ"
    cmp -s "$out/$name.a.out" "$out/$name.c.out" || verdict="ALLOY DIFFERS"
    [ "$verdict" = ok ] || status=1
    printf '%-14s %9s %9s %9s  %s\n' "$name" "$a" "$c" "$g" "$verdict $note"
    if [ -f "$here/c/${name}_std.cc" ] && clang++ -O3 -march=native -o "$out/$name.cc" "$here/c/${name}_std.cc"; then
        c=$(best "$out/$name.cc" "$out/$name.cc.out")
        verdict="C++ standard library"
        cmp -s "$out/$name.a.out" "$out/$name.cc.out" || verdict="C++ DIFFERS" status=1
        printf '%-14s %9s %9s %9s  %s\n' "  $name (C++)" "" "$c" "" "$verdict"
    fi
    if [ -f "$here/rust/$name.rs" ] && command -v rustc >/dev/null &&
        rustc -C opt-level=3 -C target-cpu=native -C panic=abort -o "$out/$name.r" "$here/rust/$name.rs"; then
        r=$(best "$out/$name.r" "$out/$name.r.out")
        verdict=Rust
        cmp -s "$out/$name.a.out" "$out/$name.r.out" || verdict="RUST DIFFERS" status=1
        printf '%-14s %9s %9s %9s  %s\n' "  $name (Rust)" "" "$r" "" "$verdict"
    fi
done
exit $status
