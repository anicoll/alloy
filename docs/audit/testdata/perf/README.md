Raw data and scripts for docs/audit/performance.md (issue #92 section 12).
- reusebuf/, httpreq/, compress/: bench/reproduce.sh outputs (raw.json, summary.md, coverage.txt), 20 pairs
  (compress 10), GOMAXPROCS=2. reusebuf and httpreq/ were collected under load avg 3.3-3.7.
- httpreq-lowload/: httpreq rerun at load avg ~1.1.
- typed/: bench/pair outputs for the typed-reuse corpus, 20 pairs, GOMAXPROCS=2, collected under load 3.5 -> 1.8.
- append-slots-raw.json: interleaved wall times, appendgrow and slotcache (drv.py), 15 pairs, load ~1.5-1.8.
- analysis-paired.txt: output of scripts/an.py (geo mean and t95 on log paired ratios, median + bootstrap).
- scripts/: run1.sh, run2.sh, drv.py, an.py exactly as run. environment.txt, log*.txt: uptime/load per batch.
