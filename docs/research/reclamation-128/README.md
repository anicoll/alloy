# Issue #128: deterministic reclamation feasibility (work in progress)

Analysis only. `golife coverage -reclamation` classifies every heap
allocation into one primary lifetime class, lists outstanding obligations and
ranked blockers, and evaluates hypothetical strategies A to E. It authorises
nothing and implements no reclamation.

- `reproduce.sh` runs the nine development workloads (never the frozen
  holdout v2) at two scopes: `application` (the workload package) and `all`
  (every dependency, the standard library included).
- `results/application/` holds text and JSON; `results/all/` holds text and
  `summary.md` only, because its JSON is about 170 MB. Run `reproduce.sh`
  to regenerate it.
- `summarise.py` renders `summary.md` from the JSON.

Not done yet: the written interpretation, the GC-savings limitations
section, and the research decision.
