#!/bin/bash
# Differential harness for the #92 §5-7 reproducers.
# usage: _storage-transform-runtime-harness.sh <reproducer dir> [golife reuse flags...]
# Builds golife from the repository, rewrites the program with `golife reuse -out`,
# builds original and rewritten (go build -overlay), runs both and diffs stdout and exit code.
set -u
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../../.." && pwd)
dir=$(cd "$1" && pwd); shift
tmp=$(mktemp -d)
(cd "$root" && go build -o "$tmp/golife" ./cmd/golife) || exit 1
cd "$dir"
"$tmp/golife" reuse -out "$tmp/out" "$@" . > "$tmp/report.txt" 2>&1; echo "golife exit: $?"
grep -E 'TRANSFORMED|REJECTED|golife reuse:' "$tmp/report.txt" | sed "s#$dir/##" | cut -c1-200
go build -o "$tmp/orig" . || exit 1
if [ -f "$tmp/out/overlay.json" ]; then
  go build -overlay "$tmp/out/overlay.json" -o "$tmp/new" . || { echo "REWRITTEN PROGRAM DOES NOT BUILD"; exit 0; }
else
  cp "$tmp/orig" "$tmp/new"
fi
"$tmp/orig" > "$tmp/orig.out" 2>"$tmp/orig.err"; echo "exit $?" >> "$tmp/orig.out"
"$tmp/new" > "$tmp/new.out" 2>"$tmp/new.err"; echo "exit $?" >> "$tmp/new.out"
echo "--- original stdout"; cat "$tmp/orig.out"
echo "--- rewritten stdout"; cat "$tmp/new.out"
if diff -q "$tmp/orig.out" "$tmp/new.out" >/dev/null; then echo "RESULT: identical"; else echo "RESULT: DIFFERENT"; fi
rm -rf "$tmp"
