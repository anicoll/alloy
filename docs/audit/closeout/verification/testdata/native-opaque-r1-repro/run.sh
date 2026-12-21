#!/bin/sh
# usage: run.sh bin dir...
G=$1; shift
R=/home/anicoll/dev/alloy-wt/_verify-native-opaque/testdata/native_opaque
for d in "$@"; do
  out=$(cd $R/$d && GOMAXPROCS=4 timeout 120 $G run -shadow=native -format=json . 2>/tmp/claude-1000/s/448568386658/scratchpad/err.$d)
  c=$(echo "$out" | grep '"complete"' | sed "s/.*: //; s/,//")
  v=$(echo "$out" | grep '^  "violations"' | tr -dc 0-9)
  g=$(echo "$out" | grep '^  "coverage_gaps"' | tr -dc 0-9)
  e=$(grep -m1 -i "error\|\.go:[0-9]*:[0-9]*:" /tmp/claude-1000/s/448568386658/scratchpad/err.$d | head -c 160)
  printf '%s\tcomplete=%s viol=%s gaps=%s %s\n' "$d" "$c" "$v" "$g" "$e"
done
