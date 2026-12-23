Random aliasing programs for `golife reuse`.

    cd /tmp/reva5 && NOFORCE=1 KINDS=bytes,typed,regions CELL=1 J=3 python3 gen/run.py bin/golife-head 10000 40 240 /tmp/reva5/work gtr

- `gen.py SEED N DIR` writes `orig` and `forced` (each site always reuses its storage) and `kinds.json`. The same seed gives the same program.
  `CELL` is the share of the small language about T, *T, **T, their merges, helpers and carriers (class Cell); the rest is the wide typed language
  of the brief (class Fn). `KINDS` selects the strategies. In the wide language every eighth seed has recursive helpers.
- `run.py GOLIFE SEED0 FILES N WORKDIR [flagsets]` rewrites, builds, runs and compares per function. g/t/r are -growth/-typed/-regions, f is the
  stack filter on. Differences go to WORKDIR/diffs.jsonl, totals to WORKDIR/totals.json. Without `NOFORCE` it also counts wrong-if-reused.
- `reduce.py GOLIFE PROGRAMDIR K OUT` cuts function K down while the difference stays (KEEPLIB=1 keeps the library, much faster).
- `extract.py`, `check.sh` (one program on all versions), `why.py` (reasons for declines), `mut.sh` (mutants of the fixes), `fix.py` (fixtures).
- `../gen7` is the same with library and helpers in a second package (`xpkg.py`).
