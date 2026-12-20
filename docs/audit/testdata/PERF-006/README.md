# PERF-006: the mutablecache hand-reuse control changes the data structure, not only the allocation

Code: bench/mutablecache/main.go `runStock` (lines ~35-44) stores values in `map[int][]byte`;
`handCache` (lines ~46-58) stores them in `[cacheSlots][]byte` indexed by id. The "hand-reuse" mode
therefore removes both the allocation and the map insert/lookup/hash.

Reproduce (15 interleaved, order-randomised pairs, GOMAXPROCS=2, uptime load 0.7 at start):

    go build -o $B/mc ./bench/mutablecache; go build -o $B/sc ./bench/slotcache
    GOMAXPROCS=2 python3 drv2.py $B mapctl.json

Observed (paired wall ratio, t95 on log ratios):

    mutablecache  hand(array)/stock(map)                 0.381 [0.364, 0.400]   (2.6x; HOLDOUT.md records 2.9x)
    slotcache mapcache hand(over the map)/stock(map)     0.853 [0.840, 0.867]   (a different workload with the same
                                                                                 allocation shape but the map kept)

So most of the 2.6x cannot be attributed to allocation reuse. bench/RESULTS-slots.md section 4 already
says this for mapcache (14%); HOLDOUT.md and bench/RESULTS-v2.md still present 2.9x as the manual reuse
result. mutablecache trials last 4-13 ms per process.
