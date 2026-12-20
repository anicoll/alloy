#!/bin/bash
cd /home/anicoll/dev/alloy-wt/audit-performance
S=/tmp/claude-1000/s/perf
for spec in "reusebuf 5000" "httpreq 5000"; do
  set -- $spec
  echo "== $1 start $(date -u +%FT%TZ) $(uptime)" >> $S/log1.txt
  GOMAXPROCS=2 OPS=$2 REUSE_FLAGS=-trust-io-contract SEED=1 bench/reproduce.sh $1 20 $S/out-$1 > $S/$1.stdout 2> $S/$1.stderr
  echo "== $1 end $(date -u +%FT%TZ) $(uptime)" >> $S/log1.txt
done
