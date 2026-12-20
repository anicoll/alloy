#!/bin/bash
cd /home/anicoll/dev/alloy-wt/audit-performance
S=/tmp/claude-1000/s/perf
while ! grep -q 'httpreq end' $S/log1.txt; do sleep 10; done
B=$S/bin2; mkdir -p $B
go build -o $B/golife ./cmd/golife
go build -o $B/typed ./bench/typedreuse
$B/golife reuse -typed -trust-decoders -dir bench/typedreuse -out $B/typedgen . > $B/typed-report.txt
go build -overlay $B/typedgen/overlay.json -o $B/typedalloy ./bench/typedreuse
for W in recscalar recstrings recslices recptrs nested typedslice; do
  echo "== typed $W $(date -u +%T) $(uptime)" >> $S/log2.txt
  A="-workload=$W -ops=2000 -seed=1"
  GOMAXPROCS=2 go run ./bench/pair -pairs 20 -seed 1 -out $S/typed-$W.json \
   -config "A-stock=$B/typed -mode=stock $A" -config "C-hand=$B/typed -mode=hand $A" -config "E-generated=$B/typedalloy -mode=stock $A" > $S/typed-$W.md 2>>$S/log2.txt
done
# append + slot workloads (text output) via interleaved python driver
go build -o $B/ag ./bench/appendgrow
$B/golife reuse -growth -dir bench/appendgrow -out $B/aggen . > $B/ag-report.txt
go build -overlay $B/aggen/overlay.json -o $B/agalloy ./bench/appendgrow
go build -o $B/sc ./bench/slotcache
$B/golife reuse -slots -dir bench/slotcache -out $B/scgen . > $B/sc-report.txt
go build -overlay $B/scgen/overlay.json -o $B/scalloy ./bench/slotcache
echo "== text-drivers $(date -u +%T) $(uptime)" >> $S/log2.txt
GOMAXPROCS=2 python3 $S/drv.py $B > $S/text.json 2>>$S/log2.txt
echo "== all done $(date -u +%T) $(uptime)" >> $S/log2.txt
